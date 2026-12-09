package appservice

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/bau59/vps-backup/internal/model"
	"github.com/google/uuid"
)

const schedulerTaskName = "VPS Backup Scheduler"

func (s *AppService) RunScheduler(ctx context.Context) error {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	s.runDueSchedules(time.Now())
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			s.runDueSchedules(now)
		}
	}
}

var schedulerCycleMu sync.Mutex

func (s *AppService) runDueSchedules(now time.Time) {
	if !schedulerCycleMu.TryLock() { return }
	if err := s.store.Reload(); err != nil { schedulerCycleMu.Unlock(); return }
	profiles, err := s.GetProfiles()
	if err != nil { schedulerCycleMu.Unlock(); return }
	type dueProfile struct { profile model.Profile; scheduledAt time.Time; markerID string }
	due := make([]dueProfile, 0)
	for _, profile := range profiles {
		scheduledAt, ok := scheduleDueAt(profile.Schedule, now)
		if !ok || s.hasScheduleMarker(profile.ID, scheduledAt, now) { continue }
		markerID := uuid.NewString()
		marker := model.OperationLog{
			ID: markerID, Kind:"schedule", ProfileID:profile.ID, ProfileName:profile.Name,
			Status:"running", Message:"scheduled_at="+scheduledAt.Format(time.RFC3339),
			StartedAt:scheduledAt.UTC(), CompletedAt:now.UTC(),
		}
		if err := s.store.AppendOperation(marker); err != nil { continue }
		due = append(due, dueProfile{profile:profile, scheduledAt:scheduledAt, markerID:markerID})
	}
	if len(due) == 0 { schedulerCycleMu.Unlock(); return }
	go func() {
		defer schedulerCycleMu.Unlock()
		for _, item := range due {
			started := time.Now().UTC()
			_, runErr := s.RunBackup(item.profile.ServerID, item.profile.ID)
			status, message := "success", "Запуск по расписанию завершён."
			if runErr != nil { status, message = "error", runErr.Error() }
			markerMessage := "scheduled_at=" + item.scheduledAt.Format(time.RFC3339) + " | " + message
			_ = s.store.UpdateOperation(item.markerID, status, markerMessage, time.Now().UTC(), time.Since(started).Milliseconds())
			s.recordOperation("scheduled_backup", item.profile, "", status, message, started, 0)
		}
	}()
}

func (s *AppService) hasScheduleMarker(profileID string, scheduledAt, now time.Time) bool {
	key := "scheduled_at=" + scheduledAt.Format(time.RFC3339)
	for _, operation := range s.store.Operations(500) {
		if operation.Kind != "schedule" || operation.ProfileID != profileID || !strings.HasPrefix(operation.Message, key) { continue }
		if operation.Status == "success" { return true }
		if (operation.Status == "running" || operation.Status == "error") && now.Sub(operation.CompletedAt) < 15*time.Minute { return true }
	}
	return false
}

func scheduleDueAt(schedule model.BackupSchedule, now time.Time) (time.Time, bool) {
	if !schedule.Enabled { return time.Time{}, false }
	location := time.Local
	if schedule.Timezone != "" && schedule.Timezone != "Local" {
		loaded, err := time.LoadLocation(schedule.Timezone)
		if err != nil { return time.Time{}, false }
		location = loaded
	}
	localNow := now.In(location)
	var scheduledAt time.Time
	switch schedule.Frequency {
	case "daily", "weekly", "monthly", "weekdays", "three-times-weekly":
		clock, err := time.Parse("15:04", schedule.Time)
		if err != nil { return time.Time{}, false }
		scheduledAt = time.Date(localNow.Year(), localNow.Month(), localNow.Day(), clock.Hour(), clock.Minute(), 0, 0, location)
		if schedule.Frequency == "weekdays" && (localNow.Weekday() == time.Saturday || localNow.Weekday() == time.Sunday) { return time.Time{}, false }
		if schedule.Frequency == "three-times-weekly" && localNow.Weekday() != time.Monday && localNow.Weekday() != time.Wednesday && localNow.Weekday() != time.Friday { return time.Time{}, false }
		if schedule.Frequency == "weekly" && int(localNow.Weekday()) != schedule.Weekday { return time.Time{}, false }
		if schedule.Frequency == "monthly" && localNow.Day() != schedule.DayOfMonth { return time.Time{}, false }
	case "interval":
		if schedule.IntervalMinutes < 15 || schedule.StartAt.IsZero() { return time.Time{}, false }
		start := schedule.StartAt.In(location)
		interval := time.Duration(schedule.IntervalMinutes) * time.Minute
		if localNow.Before(start) { return time.Time{}, false }
		elapsed := localNow.Sub(start)
		scheduledAt = start.Add((elapsed / interval) * interval)
	default:
		return time.Time{}, false
	}
	if localNow.Before(scheduledAt) { return time.Time{}, false }
	return scheduledAt, true
}

func (s *AppService) GetSchedulerStatus() bool {
	switch runtime.GOOS {
	case "linux":
		path, err := schedulerUnitPath()
		if err != nil { return false }
		if _, err := os.Stat(path); err != nil { return false }
		return exec.Command("systemctl", "--user", "is-enabled", "vps-backup-scheduler.service").Run() == nil
	case "darwin":
		path, err := schedulerLaunchAgentPath()
		if err != nil { return false }
		_, err = os.Stat(path)
		return err == nil
	case "windows":
		return exec.Command("schtasks.exe", "/Query", "/TN", schedulerTaskName).Run() == nil
	default:
		return false
	}
}

func (s *AppService) InstallSchedulerRunner() error {
	executable, err := os.Executable()
	if err != nil { return fmt.Errorf("resolve application executable: %w", err) }
	switch runtime.GOOS {
	case "linux":
		path, err := schedulerUnitPath()
		if err != nil { return err }
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil { return err }
		unit := "[Unit]\nDescription=VPS Backup scheduled backup runner\nAfter=default.target\n\n[Service]\nType=simple\nExecStart=" + systemdQuote(executable) + " --scheduler\nRestart=always\nRestartSec=15\n\n[Install]\nWantedBy=default.target\n"
		if err := os.WriteFile(path, []byte(unit), 0600); err != nil { return err }
		if output, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil { return fmt.Errorf("systemd user daemon reload: %w: %s", err, strings.TrimSpace(string(output))) }
		if output, err := exec.Command("systemctl", "--user", "enable", "--now", "vps-backup-scheduler.service").CombinedOutput(); err != nil { return fmt.Errorf("enable scheduler service: %w: %s", err, strings.TrimSpace(string(output))) }
		return nil
	case "darwin":
		path, err := schedulerLaunchAgentPath()
		if err != nil { return err }
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil { return err }
		plist := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n<plist version=\"1.0\"><dict><key>Label</key><string>com.bau59.vps-backup.scheduler</string><key>ProgramArguments</key><array><string>" + xmlEscape(executable) + "</string><string>--scheduler</string></array><key>RunAtLoad</key><true/><key>KeepAlive</key><true/></dict></plist>"
		if err := os.WriteFile(path, []byte(plist), 0600); err != nil { return err }
		currentUser, userErr := user.Current()
		if userErr != nil { return userErr }
		uid := currentUser.Uid
		_ = exec.Command("launchctl", "bootout", "gui/"+uid, path).Run()
		if output, err := exec.Command("launchctl", "bootstrap", "gui/"+uid, path).CombinedOutput(); err != nil { return fmt.Errorf("load LaunchAgent: %w: %s", err, strings.TrimSpace(string(output))) }
		return nil
	case "windows":
		taskCommand := fmt.Sprintf("\"%s\" --scheduler", executable)
		output, err := exec.Command("schtasks.exe", "/Create", "/SC", "ONLOGON", "/TN", schedulerTaskName, "/TR", taskCommand, "/F").CombinedOutput()
		if err != nil { return fmt.Errorf("create scheduled task: %w: %s", err, strings.TrimSpace(string(output))) }
		if output, err := exec.Command("schtasks.exe", "/Run", "/TN", schedulerTaskName).CombinedOutput(); err != nil { return fmt.Errorf("start scheduler task: %w: %s", err, strings.TrimSpace(string(output))) }
		return nil
	default:
		return fmt.Errorf("background scheduler is not supported on %s", runtime.GOOS)
	}
}

func (s *AppService) RemoveSchedulerRunner() error {
	switch runtime.GOOS {
	case "linux":
		path, err := schedulerUnitPath()
		if err != nil { return err }
		_ = exec.Command("systemctl", "--user", "disable", "--now", "vps-backup-scheduler.service").Run()
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) { return err }
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
		return nil
	case "darwin":
		path, err := schedulerLaunchAgentPath()
		if err != nil { return err }
		_ = exec.Command("launchctl", "bootout", "gui/"+schedulerUID(), path).Run()
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) { return err }
		return nil
	case "windows":
		output, err := exec.Command("schtasks.exe", "/Delete", "/TN", schedulerTaskName, "/F").CombinedOutput()
		if err != nil && !strings.Contains(strings.ToLower(string(output)), "cannot find") { return fmt.Errorf("remove scheduled task: %w: %s", err, strings.TrimSpace(string(output))) }
		return nil
	default:
		return fmt.Errorf("background scheduler is not supported on %s", runtime.GOOS)
	}
}

func schedulerUnitPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil { return "", err }
	return filepath.Join(configDir, "systemd", "user", "vps-backup-scheduler.service"), nil
}

func schedulerLaunchAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil { return "", err }
	return filepath.Join(home, "Library", "LaunchAgents", "com.bau59.vps-backup.scheduler.plist"), nil
}

func systemdQuote(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	value = strings.ReplaceAll(value, " ", "\\x20")
	return value
}

func xmlEscape(value string) string {
	value = strings.ReplaceAll(value, "&", "&amp;")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, ">", "&gt;")
	return value
}

func schedulerUID() string {
	currentUser, err := user.Current()
	if err != nil { return "" }
	return currentUser.Uid
}
