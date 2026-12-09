package appservice

import (
	"testing"
	"time"

	"github.com/bau59/vps-backup/internal/model"
)

func TestScheduleDueAt(t *testing.T) {
	location, err := time.LoadLocation("UTC")
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 9, 3, 0, 0, 0, location)
	tests := []struct {
		name string
		schedule model.BackupSchedule
		want bool
	}{
		{name:"daily due",schedule:model.BackupSchedule{Enabled:true,Frequency:"daily",Time:"02:00",Timezone:"UTC"},want:true},
		{name:"daily not yet due",schedule:model.BackupSchedule{Enabled:true,Frequency:"daily",Time:"04:00",Timezone:"UTC"},want:false},
		{name:"weekly due",schedule:model.BackupSchedule{Enabled:true,Frequency:"weekly",Time:"02:00",Weekday:int(time.Wednesday),Timezone:"UTC"},want:true},
		{name:"weekly wrong day",schedule:model.BackupSchedule{Enabled:true,Frequency:"weekly",Time:"02:00",Weekday:int(time.Tuesday),Timezone:"UTC"},want:false},
		{name:"monthly due",schedule:model.BackupSchedule{Enabled:true,Frequency:"monthly",Time:"02:00",DayOfMonth:9,Timezone:"UTC"},want:true},
		{name:"interval due",schedule:model.BackupSchedule{Enabled:true,Frequency:"interval",IntervalMinutes:60,StartAt:time.Date(2026,12,9,1,0,0,0,location),Timezone:"UTC"},want:true},
		{name:"interval not yet due",schedule:model.BackupSchedule{Enabled:true,Frequency:"interval",IntervalMinutes:60,StartAt:time.Date(2026,12,9,3,30,0,0,location),Timezone:"UTC"},want:false},
		{name:"disabled",schedule:model.BackupSchedule{Enabled:false,Frequency:"daily",Time:"02:00",Timezone:"UTC"},want:false},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T) {
			_, got := scheduleDueAt(test.schedule,now)
			if got != test.want { t.Fatalf("scheduleDueAt() = %v, want %v",got,test.want) }
		})
	}
}

func TestWeekdaySchedulePresets(t *testing.T) {
	for day := 7; day <= 13; day++ {
		now := time.Date(2026,12,day,3,0,0,0,time.UTC)
		for _, frequency := range []string{"weekdays","three-times-weekly"} {
			_, got := scheduleDueAt(model.BackupSchedule{Enabled:true,Frequency:frequency,Time:"02:00",Timezone:"UTC"},now)
			want := day <= 11
			if frequency == "three-times-weekly" { want = day == 7 || day == 9 || day == 11 }
			if got != want { t.Fatalf("%s day %d: got %v want %v",frequency,day,got,want) }
		}
	}
}
