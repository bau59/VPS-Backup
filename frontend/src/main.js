import Alpine from "alpinejs";
import { AppService } from "../bindings/github.com/bau59/vps-backup/internal/appservice";
import "./style.css";

window.Alpine = Alpine;

Alpine.data("app", () => ({
  view: "servers",
  loading: false,
  error: "",
  servers: [],
  profiles: [],
  profileOptions: { targets: [], presets: [] },
  appInfo: {},
  schedulerInstalled: false,
  operations: [],
  maintenanceModalOpen: false,
  maintenanceProfile: null,
  maintenanceBusy: false,
  maintenanceError: "",
  preflightReport: null,
  repositoryStats: null,
  retentionPreview: null,
  retentionConfirmed: false,
  integritySubset: "5%",
  serverFormOpen: false,
  serverForm: {},
  connectionResult: null,
  connectionBusy: false,
  formError: "",
  profileFormOpen: false,
  profileForm: {},
  profileFormInitialState: "",
  profileDiscardConfirmOpen: false,
  profileSaveBusy: false,
  retentionAdvanced: false,
  discoveryItems: [],
  discoveryWarnings: [],
  discoveryBusy: false,
  discoveryVersion: 0,
  profileBrowser: false,
  browserItemIndex: -1,
  backupProgress: null,
  backupCheckpoint: null,
  backupFresh: false,
  backupProgressSpeed: 0,
  backupProgressLastBytes: 0,
  backupProgressLastAt: 0,
  historyPassword: "",
  historyRepositoryStatus: null,
  profilePathsText: "",
  profileExcludesText: "",
  browserOpen: false,
  browserBusy: false,
  browserError: "",
  browseServer: null,
  browsePath: "/",
  remoteEntries: [],
  selectedProfileId: "",
  deleteConfirmation: null,
  deleteBusy: false,
  deleteError: "",
  backupModalOpen: false,
  backupForm: {},
  backupPassword: "",
  backupRepositoryStatus: null,
  backupBusy: false,
  backupError: "",
  backupResult: null,
  historyModalOpen: false,
  historyBusy: false,
  historyError: "",
  historyProfileId: "",
  historyProfileName: "",
  historySnapshots: [],
  restoreModalOpen: false,
  restoreBusy: false,
  restoreError: "",
  restoreManifest: null,
  restoreSnapshot: null,
  restoreProfileId: "",
  restoreProfileName: "",
  restoreServerId: "",
  restoreConfirmed: false,
  restoreResult: null,
  restoreProgress: null,
  restoreSelectedSnapshotIDs: [],
  restoreConflictReport: null,
  restoreConflictConfirmed: false,

  async init() {
    try {
      this.appInfo = await AppService.GetAppInfo();
      this.profileOptions = await AppService.GetProfileOptions();
      this.schedulerInstalled = await AppService.GetSchedulerStatus();
      await this.refresh();
    } catch (error) {
      this.error = this.errorMessage(error);
    }
  },

  async refresh() {
    this.loading = true;
    this.error = "";
    try {
      const results = await Promise.all([AppService.GetServers(), AppService.GetProfiles()]);
      this.servers = results[0] || [];
      this.profiles = results[1] || [];
      if (this.view === "operations") await this.loadOperations();
    } catch (error) {
      this.error = this.errorMessage(error);
    } finally {
      this.loading = false;
    }
  },

  async loadOperations() {
    try { this.operations = await AppService.GetOperationLogs(200) || []; }
    catch (error) { this.error = this.errorMessage(error); }
  },

  async toggleScheduler() {
    this.maintenanceError = "";
    try {
      if (this.schedulerInstalled) await AppService.RemoveSchedulerRunner();
      else await AppService.InstallSchedulerRunner();
      this.schedulerInstalled = await AppService.GetSchedulerStatus();
    } catch (error) { this.maintenanceError = this.errorMessage(error); }
  },

  async openMaintenance(profile) {
    this.maintenanceProfile = profile;
    this.maintenanceModalOpen = true;
    this.maintenanceBusy = true;
    this.maintenanceError = "";
    this.preflightReport = null;
    this.repositoryStats = null;
    this.retentionPreview = null;
    this.retentionConfirmed = false;
    try {
      await this.runPreflight();
      await this.refreshRepositoryStats();
    } finally { this.maintenanceBusy = false; }
  },

  async runPreflight() {
    if (!this.maintenanceProfile) return;
    try { this.preflightReport = await AppService.CheckProfile(this.maintenanceProfile.id); }
    catch (error) { this.maintenanceError = this.errorMessage(error); }
  },

  async refreshRepositoryStats() {
    if (!this.maintenanceProfile) return;
    try { this.repositoryStats = await AppService.GetRepositoryStats(this.maintenanceProfile.id); }
    catch (error) { this.repositoryStats = null; }
  },

  async previewRetention() {
    if (!this.maintenanceProfile) return;
    this.maintenanceBusy = true;
    this.maintenanceError = "";
    try { this.retentionPreview = await AppService.PreviewProfileRetention(this.maintenanceProfile.id); }
    catch (error) { this.maintenanceError = this.errorMessage(error); }
    finally { this.maintenanceBusy = false; }
  },

  async applyRetention() {
    if (!this.retentionConfirmed) { this.maintenanceError = "Подтвердите удаление снимков согласно политике хранения."; return; }
    this.maintenanceBusy = true;
    this.maintenanceError = "";
    try {
      this.retentionPreview = await AppService.ApplyProfileRetention(this.maintenanceProfile.id);
      this.retentionConfirmed = false;
      await this.refreshRepositoryStats();
      await this.loadOperations();
    } catch (error) { this.maintenanceError = this.errorMessage(error); }
    finally { this.maintenanceBusy = false; }
  },

  async checkIntegrity() {
    if (!this.maintenanceProfile) return;
    this.maintenanceBusy = true;
    this.maintenanceError = "";
    try {
      await AppService.CheckProfileRepository(this.maintenanceProfile.id, this.integritySubset);
      this.maintenanceError = "Проверка целостности завершена успешно.";
      await this.loadOperations();
    } catch (error) { this.maintenanceError = this.errorMessage(error); }
    finally { this.maintenanceBusy = false; }
  },

  emptyServerForm() {
    return {
      id: "", name: "", host: "", port: 22, username: "root",
      authMethod: "password", privateKeyPath: "", password: "",
      keyPassphrase: "", hostKeyFingerprint: ""
    };
  },

  openNewServer() {
    this.serverForm = this.emptyServerForm();
    this.connectionResult = null;
    this.formError = "";
    this.serverFormOpen = true;
  },

  editServer(server) {
    this.serverForm = { ...server, password: "", keyPassphrase: "" };
    this.connectionResult = null;
    this.formError = "";
    this.serverFormOpen = true;
  },

  async selectPrivateKey() {
    try {
      const filename = await AppService.SelectPrivateKeyFile();
      if (filename) this.serverForm.privateKeyPath = filename;
    } catch (error) {
      this.formError = this.errorMessage(error);
    }
  },

  async selectBackupDirectory() {
    try {
      const directory = await AppService.SelectBackupDirectory();
      if (directory) this.profileForm.storagePath = directory;
    } catch (error) {
      this.formError = this.errorMessage(error);
    }
  },

  async testServer() {
    this.connectionBusy = true;
    this.formError = "";
    this.connectionResult = null;
    try {
      this.connectionResult = await AppService.TestConnection({
        ...this.serverForm,
        port: Number(this.serverForm.port || 22)
      });
    } catch (error) {
      this.formError = this.errorMessage(error);
    } finally {
      this.connectionBusy = false;
    }
  },

  async trustObservedFingerprint() {
    if (!this.connectionResult?.hostKeyFingerprint) return;
    this.serverForm.hostKeyFingerprint = this.connectionResult.hostKeyFingerprint;
    await this.testServer();
  },

  async replaceObservedFingerprint() {
    if (!this.connectionResult?.hostKeyFingerprint) return;
    this.serverForm.hostKeyFingerprint = this.connectionResult.hostKeyFingerprint;
    await this.testServer();
  },

  async saveServer() {
    this.formError = "";
    try {
      await AppService.SaveServer({
        ...this.serverForm,
        port: Number(this.serverForm.port || 22)
      });
      this.serverFormOpen = false;
      await this.refresh();
    } catch (error) {
      this.formError = this.errorMessage(error);
    }
  },

  deleteServer(server) {
    this.requestDelete("server", server);
  },

  async openBrowser(server, profileBrowser = false, index = -1) {
    this.profileBrowser = profileBrowser;
    this.browserItemIndex = index;
    this.selectedProfileId = "";
    this.browseServer = server;
    this.browsePath = "/";
    this.remoteEntries = [];
    this.browserError = "";
    this.browserOpen = true;
    await this.loadRemoteDirectory("/");
  },

  async loadRemoteDirectory(remotePath) {
    if (!this.browseServer) return;
    this.browserBusy = true;
    this.browserError = "";
    try {
      this.remoteEntries = await AppService.ListRemoteDirectory(this.browseServer.id, remotePath) || [];
      this.browsePath = remotePath;
    } catch (error) {
      this.browserError = this.errorMessage(error);
    } finally {
      this.browserBusy = false;
    }
  },

  goParent() {
    if (this.browsePath === "/") return;
    const parent = this.browsePath.replace(/\/$/, "").split("/").slice(0, -1).join("/") || "/";
    this.loadRemoteDirectory(parent);
  },

  async addCurrentPathToProfile() {
    if (this.profileBrowser) { this.selectRemotePath(this.browsePath); return; }
    const profile = this.profiles.find(item => item.id === this.selectedProfileId);
    if (!profile || profile.serverId !== this.browseServer?.id) return;
    const items = [...(profile.items || [])];
    if (!items.some(item => item.type === "files" && item.sourcePath === this.browsePath)) {
      items.push({
        id: "",
        name: this.browsePath,
        type: "files",
        sourcePath: this.browsePath,
        restorePath: this.browsePath
      });
    }
    try {
      await AppService.SaveProfile({ ...profile, items });
      await this.refresh();
      this.browserOpen = false;
    } catch (error) {
      this.browserError = this.errorMessage(error);
    }
  },

  async browseProfileFiles(index = -1) {
    const server = this.servers.find(s => s.id === this.profileForm.serverId);
    if (!server) return;
    await this.openBrowser(server, true, index);
  },
  selectRemotePath(sourcePath) {
    const item = { id: "", name: sourcePath, type: "files", sourcePath, restorePath: sourcePath };
    if (this.browserItemIndex >= 0) {
      const current = this.profileForm.items[this.browserItemIndex];
      if (current) { current.sourcePath = sourcePath; current.restorePath = sourcePath; if (!current.name) current.name = sourcePath; }
    } else if (!this.profileForm.items.some(i => i.type === "files" && i.sourcePath === sourcePath)) {
      this.profileForm.items.push(item);
    }
    this.browserOpen = false;
  },
  async discoverProfileItems() {
    const version = ++this.discoveryVersion;
    const serverId = this.profileForm.serverId;
    this.discoveryItems = [];
    this.discoveryWarnings = [];
    this.discoveryBusy = !!serverId;
    if (!serverId) return;
    try {
      const result = await AppService.DiscoverBackupItems(serverId);
      if (version !== this.discoveryVersion) return;
      this.discoveryItems = result.items || [];
      this.discoveryWarnings = result.warnings || [];
    } catch (error) {
      if (version === this.discoveryVersion) this.discoveryWarnings = [this.errorMessage(error)];
    } finally {
      if (version === this.discoveryVersion) this.discoveryBusy = false;
    }
  },
  hasDiscoveredItem(item) {
    return this.profileForm.items.some(i => i.type === item.type && (i.type === "database" ? i.databaseName === item.databaseName && i.databaseEngine === item.databaseEngine : i.systemComponent === item.systemComponent));
  },
  toggleDiscoveredItem(item) {
    if (this.hasDiscoveredItem(item)) {
      this.profileForm.items = this.profileForm.items.filter(i => !(i.type === item.type && (i.type === "database" ? i.databaseName === item.databaseName && i.databaseEngine === item.databaseEngine : i.systemComponent === item.systemComponent)));
    } else {
      this.profileForm.items.push({...item, id: ""});
    }
  },
  async changeProfileServer() {
    const existing = this.profiles.find(profile => profile.id === this.profileForm.id);
    if (!existing || existing.serverId) this.profileForm.items = [];
    this.profileForm.preset = "custom";
    await this.discoverProfileItems();
  },
  newBackupItem(type) {
    if (type === "files") {
      return { id: "", name: "", type: "files", sourcePath: "", restorePath: "" };
    }
    if (type === "database") {
      return {
        id: "", name: "", type: "database",
        databaseEngine: "auto", databaseName: "", restoreDatabaseName: ""
      };
    }
    return { id: "", name: "Системный компонент", type: "system", systemComponent: "system" };
  },

  addBackupItem(type) {
    if (!Array.isArray(this.profileForm.items)) this.profileForm.items = [];
    this.profileForm.items.push(this.newBackupItem(type));
  },

  removeBackupItem(index) {
    this.profileForm.items.splice(index, 1);
  },

  backupItemTypeLabel(type) {
    const labels = { files: "Файлы", database: "База данных", system: "Компонент сервера" };
    return labels[type] || type;
  },

  systemComponentLabel(component) {
    const labels = {
      open_go_panel: "Open Go Panel",
      applications: "Приложения и проекты",
      server_files: "Файловая система сервера",
      caddy: "Caddy",
      nginx: "Nginx",
      users: "Пользователи и группы",
      system: "Системные настройки",
      systemd: "Systemd и службы",
      cron: "Cron",
      docker: "Docker",
      ssh: "SSH",
      firewall: "Firewall"
    };
    return labels[component] || component;
  },

  backupItemSummary(item) {
    if (item.type === "files") return (item.sourcePath || "Источник не задан") + " → " + (item.restorePath || "путь не задан");
    if (item.type === "database") {
      const source = item.databaseName === "*" ? "Все базы" : (item.databaseName || "БД не выбрана");
      const target = item.restoreDatabaseName === "*" ? "исходные имена" : (item.restoreDatabaseName || "имя не задано");
      return (item.databaseEngine || "auto") + " / " + source + " → " + target;
    }
    if (item.type === "system") return this.systemComponentLabel(item.systemComponent);
    return item.name || item.type;
  },

  retentionPolicies: { minimal: [3,2,1,0,0], standard: [5,3,2,3,0], frequent: [10,7,4,6,0], long: [10,7,8,12,2], total: [20,14,8,12,5] },
  retentionPreset() {
    const p = this.profileForm.retention;
    if (!p?.enabled) return "off";
    if (this.retentionAdvanced) return "custom";
    return Object.keys(this.retentionPolicies).find(k => this.retentionPolicies[k].every((v,i) => v === [p.keepLast,p.keepDaily,p.keepWeekly,p.keepMonthly,p.keepYearly][i])) || "custom";
  },
  applyRetentionPreset(key) {
    this.retentionAdvanced = key === "custom";
    if (key === "off") { this.profileForm.retention.enabled = false; return; }
    this.profileForm.retention.enabled = true;
    if (key === "custom") return;
    const values = this.retentionPolicies[key];
    if (values) ["keepLast","keepDaily","keepWeekly","keepMonthly","keepYearly"].forEach((name,i) => this.profileForm.retention[name] = values[i]);
  },
  profileFormSnapshot() {
    return JSON.stringify({
      profileForm: this.profileForm,
      profileExcludesText: this.profileExcludesText
    });
  },

  markProfileFormClean() {
    this.profileFormInitialState = this.profileFormSnapshot();
  },

  hasUnsavedProfileChanges() {
    return this.profileFormInitialState !== "" &&
      this.profileFormInitialState !== this.profileFormSnapshot();
  },

  requestCloseProfile() {
    if (this.profileSaveBusy) return;
    if (this.hasUnsavedProfileChanges()) {
      this.profileDiscardConfirmOpen = true;
      return;
    }
    this.discardProfileChanges();
  },

  handleProfileEscape() {
    if (this.profileDiscardConfirmOpen) {
      this.profileDiscardConfirmOpen = false;
      return;
    }
    if (!this.browserOpen) this.requestCloseProfile();
  },

  discardProfileChanges() {
    this.discoveryVersion++;
    this.discoveryBusy = false;
    this.profileDiscardConfirmOpen = false;
    this.profileFormOpen = false;
    this.profileFormInitialState = "";
  },

  openNewProfile() {
    const preset = this.profileOptions.presets.find(item => item.id === "custom");
    this.profileForm = {
      id: "",
      name: "",
      serverId: "",
      description: preset?.description || "",
      preset: preset?.id || "custom",
      targets: [...(preset?.targets || [])],
      items: [...(preset?.items || [])].map(item => ({ ...item })),
      includePaths: [],
      excludePatterns: [],
      storagePath: "",
      retention: { enabled: false, keepLast: 7, keepDaily: 7, keepWeekly: 4, keepMonthly: 12, keepYearly: 2 },
      schedule: { enabled: false, frequency: "daily", intervalMinutes: 60, time: "02:00", weekday: 0, dayOfMonth: 1, timezone: "Local" }
    };
    this.profileExcludesText = "";
    this.formError = "";
    this.profileSaveBusy = false;
    this.profileDiscardConfirmOpen = false;
    this.profileFormOpen = true;
    this.retentionAdvanced = false;
    this.retentionAdvanced = this.retentionPreset() === "custom";
    this.markProfileFormClean();
    this.discoverProfileItems();
  },

  applyProfilePreset() {
    const preset = this.profileOptions.presets.find(item => item.id === this.profileForm.preset);
    if (!preset) return;
    this.profileForm.targets = [...(preset.targets || [])];
    this.profileForm.items = this.discoveryItems.filter(item => (preset.items || []).some(p => p.type === item.type && (p.type === "database" || p.systemComponent === item.systemComponent))).map(item => ({ ...item, id: "" }));
    if (!this.profileForm.name) this.profileForm.name = preset.name;
    this.profileForm.description = preset.description;
  },

  profileTargetLabel(targetID) {
    return this.profileOptions.targets.find(item => item.id === targetID)?.name || targetID;
  },

  editProfile(profile) {
    this.profileForm = {
      ...profile,
      preset: profile.preset || "custom",
      targets: [...(profile.targets || [])],
      items: [...(profile.items || [])].map(item => ({ ...item })),
      storagePath: profile.storagePath || "",
      retention: { enabled: false, keepLast: 7, keepDaily: 7, keepWeekly: 4, keepMonthly: 12, keepYearly: 2, ...(profile.retention || {}) },
      schedule: { enabled: false, frequency: "daily", intervalMinutes: 60, time: "02:00", weekday: 0, dayOfMonth: 1, timezone: "Local", ...(profile.schedule || {}) }
    };
    this.profileExcludesText = (profile.excludePatterns || []).join("\n");
    this.formError = "";
    this.profileSaveBusy = false;
    this.profileDiscardConfirmOpen = false;
    this.profileFormOpen = true;
    this.retentionAdvanced = false;
    this.retentionAdvanced = this.retentionPreset() === "custom";
    this.markProfileFormClean();
    this.discoverProfileItems();
  },

  async saveProfile() {
    if (this.profileSaveBusy) return;
    this.formError = "";
    if (!this.profileForm.serverId) { this.formError = "Выберите сервер."; return; }
    const items = this.profileForm.items || [];
    if (items.length === 0) {
      this.formError = "Добавьте хотя бы один элемент: файлы, базу данных или компонент сервера.";
      return;
    }
    if (!this.profileForm.storagePath?.trim()) {
      this.formError = "Выберите папку хранения резервных копий на этом компьютере.";
      return;
    }
    const includePaths = items.filter(item => item.type === "files").map(item => item.sourcePath).filter(Boolean);
    const excludePatterns = this.profileExcludesText.split("\n").map(item => item.trim()).filter(Boolean);
    this.profileSaveBusy = true;
    try {
      await AppService.SaveProfile({
        ...this.profileForm,
        items,
        includePaths,
        excludePatterns
      });
      this.profileFormOpen = false;
      this.profileDiscardConfirmOpen = false;
      this.profileFormInitialState = "";
      await this.refresh();
      this.schedulerInstalled = await AppService.GetSchedulerStatus();
    } catch (error) {
      this.formError = this.errorMessage(error);
    } finally {
      this.profileSaveBusy = false;
    }
  },

  async openBackup(profile) {
    if (!profile.serverId) { this.editProfile(profile); this.formError = "Назначьте сервер этому профилю."; return; }
    this.backupProgress = null;
    this.backupCheckpoint = null;
    this.backupFresh = false;
    this.backupForm = {
      profileId: profile.id,
      profileName: profile.name,
      serverId: profile.serverId
    };
    this.backupPassword = "";
    this.backupRepositoryStatus = null;
    this.backupResult = null;
    this.backupError = "";
    this.backupModalOpen = true;
    await this.loadBackupRepositoryStatus();
  },

  async loadBackupRepositoryStatus() {
    if (!this.backupForm.profileId) return;
    try {
      this.backupRepositoryStatus = await AppService.GetProfileRepositoryStatus(this.backupForm.profileId);
      this.backupCheckpoint = await AppService.GetBackupCheckpoint(this.backupForm.profileId);
    } catch (error) {
      this.backupError = this.errorMessage(error);
    }
  },

  async runBackup() {
    this.backupError = "";
    this.backupResult = null;
    if (!this.backupForm.serverId) {
      this.backupError = "Выберите сервер для выполнения плана.";
      return;
    }

    this.backupBusy = true;
    this.backupProgress = null;
    this.backupProgressSpeed = 0;
    this.backupProgressLastBytes = 0;
    this.backupProgressLastAt = 0;
    let progressTimer;
    try {
      if (!this.backupRepositoryStatus?.unlocked) {
        if (!this.backupPassword) {
          throw new Error("Введите пароль Restic для создания или разблокировки хранилища.");
        }
        this.backupRepositoryStatus = await AppService.InitializeProfileRepository(
          this.backupForm.profileId,
          this.backupPassword
        );
        this.backupPassword = "";
      }

      progressTimer = setInterval(async () => {
        try {
          const progress = await AppService.GetBackupProgress(this.backupForm.profileId);
          if (!this.backupBusy) return;
          const now = Date.now();
          const bytes = Number(progress?.bytes || 0);
          if (this.backupProgressLastAt > 0 && now > this.backupProgressLastAt) {
            const measured = Math.max(0, (bytes - this.backupProgressLastBytes) * 1000 / (now - this.backupProgressLastAt));
            this.backupProgressSpeed = measured === 0 ? 0 : (this.backupProgressSpeed ? this.backupProgressSpeed * 0.7 + measured * 0.3 : measured);
          }
          this.backupProgressLastBytes = bytes;
          this.backupProgressLastAt = now;
          this.backupProgress = progress;
        } catch (_) {}
      }, 1000);
      this.backupResult = this.backupFresh
        ? await AppService.RestartBackup(this.backupForm.serverId, this.backupForm.profileId)
        : await AppService.RunBackup(this.backupForm.serverId, this.backupForm.profileId);
      this.backupFresh = false;
      await this.loadBackupRepositoryStatus();
    } catch (error) {
      this.backupError = this.errorMessage(error);
      this.backupFresh = false;
      await this.loadBackupRepositoryStatus();
    } finally {
      clearInterval(progressTimer);
      this.backupBusy = false;
    }
  },

  async cancelBackup() {
    if (!this.backupBusy) return;
    try {
      await AppService.CancelBackup();
    } catch (error) {
      this.backupError = this.errorMessage(error);
    }
  },

  async openBackupHistory(profile) {
    this.historyProfileId = profile.id;
    this.historyProfileName = profile.name;
    this.historySnapshots = [];
    this.historyError = "";
    this.historyBusy = true;
    this.historyModalOpen = true;
    this.historyPassword = "";
    this.historyRepositoryStatus = null;
    try {
      this.historyRepositoryStatus = await AppService.GetProfileRepositoryStatus(profile.id);
      if (this.historyRepositoryStatus.unlocked) this.historySnapshots = await AppService.GetProfileBackupHistory(profile.id) || [];
    } catch (error) {
      this.historyError = this.errorMessage(error);
    } finally {
      this.historyBusy = false;
    }
  },

  async unlockHistory() {
    this.historyBusy = true;
    this.historyError = "";
    try {
      this.historyRepositoryStatus = await AppService.InitializeProfileRepository(this.historyProfileId, this.historyPassword);
      this.historyPassword = "";
      if (!this.historyRepositoryStatus.unlocked) throw new Error("Не удалось открыть хранилище.");
      this.historySnapshots = await AppService.GetProfileBackupHistory(this.historyProfileId) || [];
    } catch (error) { this.historyError = this.errorMessage(error); }
    finally { this.historyBusy = false; }
  },
  isOpenGoPanelMigrationItem(item) {
    if (!item || item.skipped) return false;
    if (item.type === "files") return item.kind === "files";
    if (item.type === "database") return item.kind === "database" || item.kind === "database-globals";
    return item.type === "system" && [
      "system-applications",
      "system-open-go-panel",
      "system-open-go-panel-database"
    ].includes(item.kind);
  },

  restoreItems() {
    return (this.restoreManifest?.items || []).filter(item => this.isOpenGoPanelMigrationItem(item));
  },

  restoreExcludedCount() {
    return (this.restoreManifest?.items || []).filter(item => !item.skipped && !this.isOpenGoPanelMigrationItem(item)).length;
  },

  restoreItemDescription(item) {
    if (item.kind === "database-globals") return item.databaseEngine + " · пользователи и права доступа";
    if (item.kind === "system-applications") return "Каталоги /home, /srv, /var/www и /opt · исходные пути";
    if (item.kind === "system-open-go-panel") return "Настройки и реестры Open Go Panel · без системных служб";
    if (item.kind === "system-open-go-panel-database") return "SQLite · /var/lib/open-go-panel/panel.db";
    if (item.type === "database") return "База: " + item.databaseName + " · " + item.databaseEngine;
    if (item.type === "files") return item.sourcePath + " → " + item.restorePath;
    return item.kind;
  },

  selectedRestoreOverrides() {
    return this.restoreItems()
      .filter(item => this.restoreSelectedSnapshotIDs.includes(item.snapshotId))
      .map(item => ({
        itemId: item.itemId,
        snapshotId: item.snapshotId,
        restorePath: item.type === "files" ? item.restorePath : "",
        restoreDatabaseName: item.type === "database" && item.kind === "database" ? item.restoreDatabaseName : ""
      }));
  },

  async openRestore(snapshot) {
    this.restoreSnapshot = snapshot;
    this.restoreProfileId = this.historyProfileId;
    this.restoreProfileName = this.historyProfileName;
    this.restoreServerId = "";
    this.restoreManifest = null;
    this.restoreError = "";
    this.restoreResult = null;
    this.restoreProgress = null;
    this.restoreSelectedSnapshotIDs = [];
    this.restoreConflictReport = null;
    this.restoreConflictConfirmed = false;
    this.restoreConfirmed = false;
    this.restoreBusy = true;
    this.restoreModalOpen = true;
    try {
      this.restoreManifest = await AppService.GetBackupRunManifest(
        this.restoreProfileId,
        snapshot.id
      );
      this.restoreSelectedSnapshotIDs = this.restoreItems().map(item => item.snapshotId).filter(Boolean);
    } catch (error) {
      this.restoreError = this.errorMessage(error);
    } finally {
      this.restoreBusy = false;
    }
  },

  async checkRestoreConflicts() {
    this.restoreConflictReport = null;
    this.restoreConflictConfirmed = false;
    this.restoreError = "";
    if (!this.restoreServerId || !this.restoreManifest || !this.restoreSelectedSnapshotIDs.length) return;
    this.restoreBusy = true;
    try {
      this.restoreConflictReport = await AppService.CheckRestoreConflicts(
        this.restoreServerId,
        this.restoreProfileId,
        this.restoreSnapshot.id,
        this.restoreSelectedSnapshotIDs,
        this.selectedRestoreOverrides()
      );
    } catch (error) {
      this.restoreError = this.errorMessage(error);
    } finally {
      this.restoreBusy = false;
    }
  },

  async runRestore() {
    this.restoreError = "";
    if (!this.restoreConfirmed) {
      this.restoreError = "Подтвердите перенос выбранных данных на целевой VPS.";
      return;
    }
    if (!this.restoreServerId) {
      this.restoreError = "Выберите новый VPS.";
      return;
    }
    if (!this.restoreSelectedSnapshotIDs.length) {
      this.restoreError = "Выберите хотя бы один элемент для восстановления.";
      return;
    }
    if (!this.restoreConflictReport) {
      this.restoreError = "Сначала проверьте новый VPS.";
      return;
    }
    if (this.restoreConflictReport.errors > 0) {
      this.restoreError = "Исправьте ошибки предварительной проверки и проверьте целевой VPS повторно.";
      return;
    }
    if ((this.restoreConflictReport.conflicts > 0 || this.restoreConflictReport.warnings > 0) && !this.restoreConflictConfirmed) {
      this.restoreError = "Подтвердите, что проверили существующие данные и предупреждения целевого VPS.";
      return;
    }
    this.restoreBusy = true;
    this.restoreResult = null;
    this.restoreProgress = null;
    let progressTimer;
    try {
      progressTimer = setInterval(async () => {
        try {
          const progress = await AppService.GetRestoreProgress(this.restoreProfileId);
          if (this.restoreBusy) this.restoreProgress = progress;
        } catch (_) {}
      }, 500);
      this.restoreResult = await AppService.RestoreBackupItems(
        this.restoreServerId,
        this.restoreProfileId,
        this.restoreSnapshot.id,
        this.restoreSelectedSnapshotIDs,
        this.selectedRestoreOverrides()
      );
    } catch (error) {
      this.restoreError = this.errorMessage(error);
    } finally {
      clearInterval(progressTimer);
      this.restoreBusy = false;
    }
  },

  toggleRestoreItem(snapshotID) {
    this.restoreConflictReport = null;
    this.restoreConflictConfirmed = false;
    if (this.restoreSelectedSnapshotIDs.includes(snapshotID)) {
      this.restoreSelectedSnapshotIDs = this.restoreSelectedSnapshotIDs.filter(id => id !== snapshotID);
    } else {
      this.restoreSelectedSnapshotIDs.push(snapshotID);
    }
  },

  async cancelRestore() {
    if (!this.restoreBusy) return;
    try {
      await AppService.CancelRestore();
    } catch (error) {
      this.restoreError = this.errorMessage(error);
    }
  },

  closeRestore() {
    if (this.restoreBusy) return;
    this.restoreModalOpen = false;
  },

  formatDateTime(value) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
  },

  deleteProfile(profile) {
    this.requestDelete("profile", profile);
  },

  requestDelete(type, item) {
    this.deleteConfirmation = { type, id: item.id, name: item.name };
    this.deleteError = "";
  },

  cancelDelete() {
    if (this.deleteBusy) return;
    this.deleteConfirmation = null;
    this.deleteError = "";
  },

  async confirmDelete() {
    const pending = this.deleteConfirmation;
    if (!pending || this.deleteBusy) return;

    this.deleteBusy = true;
    this.deleteError = "";
    try {
      if (pending.type === "server") {
        await AppService.DeleteServer(pending.id);
      } else if (pending.type === "profile") {
        await AppService.DeleteProfile(pending.id);
      } else {
        throw new Error("Неизвестный тип записи для удаления.");
      }

      this.deleteConfirmation = null;
      await this.refresh();
    } catch (error) {
      this.deleteError = this.errorMessage(error);
    } finally {
      this.deleteBusy = false;
    }
  },

  formatTransferRate(value) {
    return this.formatBytes(value) + "/с";
  },

  formatBytes(value) {
    if (!value) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let size = value;
    let unit = 0;
    while (size >= 1024 && unit < units.length - 1) {
      size /= 1024;
      unit++;
    }
    return size.toFixed(unit === 0 ? 0 : 1) + " " + units[unit];
  },

  errorMessage(error) {
    if (typeof error === "string") return error;
    return error?.message || String(error);
  }
}));

Alpine.start();
