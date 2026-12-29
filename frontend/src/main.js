import Alpine from "alpinejs";
import { AppService } from "../bindings/github.com/bau59/vps-backup/internal/appservice";
import "./style.css";

window.Alpine = Alpine;

let customSelectSequence = 0;

Alpine.directive("select-ui", (el, { expression }, { effect, cleanup, evaluate }) => {
  if (!(el instanceof HTMLSelectElement)) return;

  const id = "vps-select-" + (++customSelectSequence);
  const wrapper = document.createElement("span");
  wrapper.className = "custom-select";
  el.parentNode.insertBefore(wrapper, el);
  wrapper.appendChild(el);

  el.classList.add("custom-select-native");
  el.setAttribute("aria-hidden", "true");
  el.tabIndex = -1;

  const trigger = document.createElement("span");
  trigger.className = "custom-select-trigger";
  trigger.tabIndex = el.disabled ? -1 : 0;
  trigger.setAttribute("role", "combobox");
  trigger.setAttribute("aria-haspopup", "listbox");
  trigger.setAttribute("aria-expanded", "false");
  trigger.setAttribute("aria-controls", id + "-listbox");
  const fieldLabel = el.closest(".field")?.querySelector(":scope > span")?.textContent?.trim();
  trigger.setAttribute("aria-label", fieldLabel || el.getAttribute("aria-label") || "Выбор значения");

  const value = document.createElement("span");
  value.className = "custom-select-value";
  const chevron = document.createElement("span");
  chevron.className = "custom-select-chevron";
  chevron.setAttribute("aria-hidden", "true");
  trigger.append(value, chevron);
  wrapper.appendChild(trigger);

  const menu = document.createElement("div");
  menu.className = "custom-select-menu";
  menu.id = id + "-listbox";
  menu.setAttribute("role", "listbox");
  menu.hidden = true;
  document.body.appendChild(menu);

  let optionButtons = [];
  let activeIndex = -1;
  let isOpen = false;
  let typeahead = "";
  let typeaheadTimer = null;

  const options = () => Array.from(el.options);
  const selectedIndex = () => options().findIndex(option => option.value === el.value);

  function syncModelValue() {
    const modelValue = evaluate(expression);
    if (modelValue === undefined || modelValue === null) return;
    const nextValue = String(modelValue);
    if (el.value !== nextValue && options().some(option => option.value === nextValue)) {
      el.value = nextValue;
    }
  }

  function syncSelected() {
    const currentOptions = options();
    const selected = currentOptions.find(option => option.value === el.value);
    value.textContent = selected?.label || selected?.textContent?.trim() || "Выберите значение";
    value.classList.toggle("is-placeholder", !selected || selected.value === "");
    optionButtons.forEach((button, index) => {
      const option = currentOptions[index];
      const isSelected = Boolean(option && option.value === el.value);
      button.setAttribute("aria-selected", String(isSelected));
      button.classList.toggle("is-selected", isSelected);
    });
    trigger.setAttribute("aria-disabled", String(el.disabled));
    trigger.tabIndex = el.disabled ? -1 : 0;
    wrapper.classList.toggle("is-disabled", el.disabled);
  }

  function syncOptions() {
    syncModelValue();
    const fragment = document.createDocumentFragment();
    optionButtons = options().map((option, index) => {
      const button = document.createElement("button");
      button.type = "button";
      button.className = "custom-select-option";
      button.id = id + "-option-" + index;
      button.setAttribute("role", "option");
      button.setAttribute("aria-selected", String(option.value === el.value));
      button.disabled = option.disabled;
      button.textContent = option.label || option.textContent.trim();
      button.addEventListener("pointerenter", () => setActive(index));
      button.addEventListener("click", () => choose(index));
      fragment.appendChild(button);
      return button;
    });
    menu.replaceChildren(fragment);
    syncSelected();
    if (isOpen) {
      activeIndex = selectedIndex();
      setActive(activeIndex >= 0 ? activeIndex : firstEnabledIndex());
      positionMenu();
    }
  }

  function firstEnabledIndex() {
    return options().findIndex(option => !option.disabled);
  }

  function lastEnabledIndex() {
    const currentOptions = options();
    for (let index = currentOptions.length - 1; index >= 0; index--) {
      if (!currentOptions[index].disabled) return index;
    }
    return -1;
  }

  function setActive(index) {
    const currentOptions = options();
    if (index < 0 || index >= currentOptions.length || currentOptions[index].disabled) return;
    activeIndex = index;
    optionButtons.forEach((button, buttonIndex) => {
      button.classList.toggle("is-active", buttonIndex === activeIndex);
    });
    trigger.setAttribute("aria-activedescendant", id + "-option-" + activeIndex);
    optionButtons[activeIndex]?.scrollIntoView({ block: "nearest" });
  }

  function positionMenu() {
    if (!isOpen) return;
    const rect = trigger.getBoundingClientRect();
    const viewportPadding = 12;
    const maxHeight = Math.max(120, window.innerHeight - viewportPadding * 2);
    menu.style.maxHeight = Math.min(260, maxHeight) + "px";
    menu.style.width = rect.width + "px";
    menu.style.left = Math.max(viewportPadding, Math.min(rect.left, window.innerWidth - rect.width - viewportPadding)) + "px";
    const menuHeight = Math.min(menu.scrollHeight || 220, 260);
    const below = window.innerHeight - rect.bottom - viewportPadding;
    const above = rect.top - viewportPadding;
    const placeAbove = below < Math.min(menuHeight, 180) && above > below;
    menu.style.top = (placeAbove
      ? Math.max(viewportPadding, rect.top - menuHeight - 6)
      : Math.min(window.innerHeight - menuHeight - viewportPadding, rect.bottom + 6)) + "px";
  }

  function open() {
    if (el.disabled || isOpen) return;
    syncOptions();
    isOpen = true;
    menu.hidden = false;
    wrapper.classList.add("is-open");
    trigger.setAttribute("aria-expanded", "true");
    activeIndex = selectedIndex();
    if (activeIndex < 0 || options()[activeIndex]?.disabled) activeIndex = firstEnabledIndex();
    setActive(activeIndex);
    positionMenu();
  }

  function close(restoreFocus = false) {
    if (!isOpen) return;
    isOpen = false;
    menu.hidden = true;
    wrapper.classList.remove("is-open");
    trigger.setAttribute("aria-expanded", "false");
    trigger.removeAttribute("aria-activedescendant");
    optionButtons.forEach(button => button.classList.remove("is-active"));
    activeIndex = -1;
    if (restoreFocus && !el.disabled) trigger.focus();
  }

  function choose(index) {
    const option = options()[index];
    if (!option || option.disabled || el.disabled) return;
    el.value = option.value;
    el.dispatchEvent(new Event("change", { bubbles: true }));
    syncSelected();
    close(true);
  }

  function moveActive(direction) {
    const currentOptions = options();
    if (!currentOptions.length) return;
    let index = activeIndex;
    for (let step = 0; step < currentOptions.length; step++) {
      index = (index + direction + currentOptions.length) % currentOptions.length;
      if (!currentOptions[index].disabled) {
        setActive(index);
        return;
      }
    }
  }

  function onKeydown(event) {
    if (el.disabled) return;
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      if (!isOpen) open();
      else moveActive(event.key === "ArrowDown" ? 1 : -1);
      return;
    }
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      if (!isOpen) open();
      else if (activeIndex >= 0) choose(activeIndex);
      return;
    }
    if (event.key === "Escape") {
      if (isOpen) {
        event.preventDefault();
        close(true);
      }
      return;
    }
    if (event.key === "Home" && isOpen) {
      event.preventDefault();
      setActive(firstEnabledIndex());
      return;
    }
    if (event.key === "End" && isOpen) {
      event.preventDefault();
      setActive(lastEnabledIndex());
      return;
    }
    if (event.key === "Tab") {
      close();
      return;
    }
    if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
      typeahead += event.key.toLocaleLowerCase();
      window.clearTimeout(typeaheadTimer);
      typeaheadTimer = window.setTimeout(() => { typeahead = ""; }, 650);
      const currentOptions = options();
      const start = Math.max(0, selectedIndex() + 1);
      const ordered = currentOptions.map((option, index) => ({ option, index }))
        .slice(start).concat(currentOptions.map((option, index) => ({ option, index })).slice(0, start));
      const match = ordered.find(item => !item.option.disabled &&
        (item.option.label || item.option.textContent).trim().toLocaleLowerCase().startsWith(typeahead));
      if (match) {
        if (!isOpen) open();
        setActive(match.index);
      }
    }
  }

  function onTriggerClick(event) {
    event.preventDefault();
    event.stopPropagation();
    if (isOpen) close();
    else open();
  }

  function onOutsidePointer(event) {
    if (!wrapper.contains(event.target) && !menu.contains(event.target)) close();
  }

  function onInvalid(event) {
    event.preventDefault();
    open();
    trigger.focus();
  }

  const parentLabel = el.closest("label.field");
  function onLabelClick(event) {
    if (trigger.contains(event.target) || event.target.closest(".custom-select")) return;
    event.preventDefault();
    if (!el.disabled) {
      trigger.focus();
      open();
    }
  }

  trigger.addEventListener("click", onTriggerClick);
  trigger.addEventListener("keydown", onKeydown);
  el.addEventListener("change", syncSelected);
  el.addEventListener("invalid", onInvalid);
  parentLabel?.addEventListener("click", onLabelClick);
  document.addEventListener("pointerdown", onOutsidePointer, true);
  document.addEventListener("scroll", positionMenu, true);
  window.addEventListener("resize", positionMenu);

  const observer = new MutationObserver(syncOptions);
  observer.observe(el, { childList: true, subtree: true, characterData: true, attributes: true });
  effect(() => {
    syncModelValue();
    syncSelected();
  });
  syncOptions();

  cleanup(() => {
    observer.disconnect();
    window.clearTimeout(typeaheadTimer);
    trigger.removeEventListener("click", onTriggerClick);
    trigger.removeEventListener("keydown", onKeydown);
    el.removeEventListener("change", syncSelected);
    el.removeEventListener("invalid", onInvalid);
    parentLabel?.removeEventListener("click", onLabelClick);
    document.removeEventListener("pointerdown", onOutsidePointer, true);
    document.removeEventListener("scroll", positionMenu, true);
    window.removeEventListener("resize", positionMenu);
    menu.remove();
  });
});


Alpine.data("app", () => ({
  view: "overview",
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
  unlockConfirmed: false,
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
  resticInstallBusy: false,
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
  backupProgressLastMetric: "",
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
  snapshotBrowser: null,
  snapshotBusy: false,
  snapshotError: "",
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
      if (this.view === "operations" || this.view === "overview") await this.loadOperations();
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
    this.unlockConfirmed = false;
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

  async unlockRepository() {
    if (!this.maintenanceProfile || this.maintenanceBusy || !this.unlockConfirmed) return;
    this.maintenanceBusy = true;
    this.maintenanceError = "";
    this.unlockConfirmed = false;
    try {
      await AppService.UnlockProfileRepository(this.maintenanceProfile.id);
      this.maintenanceError = "Команда unlock завершена. Повторите проверку целостности.";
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

  async installServerRestic() {
    if (!this.connectionResult?.connected || this.connectionResult?.resticInstalled || this.resticInstallBusy) return;
    this.resticInstallBusy = true;
    this.formError = "";
    try {
      this.connectionResult = await AppService.InstallServerRestic({
        ...this.serverForm,
        port: Number(this.serverForm.port || 22)
      });
    } catch (error) {
      this.formError = this.errorMessage(error);
    } finally {
      this.resticInstallBusy = false;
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
      await AppService.CheckServerRequirements(profile.serverId);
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
      await AppService.CheckServerRequirements(this.profileForm.serverId);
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
    this.backupProgressLastMetric = "";
    let progressTimer;
    try {
      if (!this.backupRepositoryStatus?.unlocked) {
        if (!this.backupPassword) {
          throw new Error("Введите пароль хранилища для создания или разблокировки.");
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
          const scanning = Number(progress?.processedBytes || 0) > 0;
          const metric = (progress?.currentItem || "") + (scanning ? ":scan" : ":stream");
          const bytes = Number(scanning ? progress?.processedBytes || 0 : progress?.bytes || 0);
          if (metric !== this.backupProgressLastMetric) {
            this.backupProgressSpeed = 0;
            this.backupProgressLastBytes = bytes;
            this.backupProgressLastAt = now;
            this.backupProgressLastMetric = metric;
          } else if (this.backupProgressLastAt > 0 && now > this.backupProgressLastAt) {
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
      await this.loadOperations();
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

  async openBackupHistory(profile, inline = false) {
    this.historyProfileId = profile.id;
    this.historyProfileName = profile.name;
    this.historySnapshots = [];
    this.historyError = "";
    this.historyBusy = true;
    this.historyModalOpen = !inline;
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

  async showProfileBackups(profile) {
    if (!profile) return;
    this.view = "backups";
    await this.selectBackupProfile(profile.id);
  },
  async selectBackupProfile(id) {
    if (this.snapshotBusy || this.historyBusy) return;
    this.snapshotBrowser = null;
    const profile = this.profiles.find(p => p.id === id);
    if (profile) await this.openBackupHistory(profile, true);
    else { this.historyProfileId = ""; this.historySnapshots = []; this.historyRepositoryStatus = null; }
  },
  sourceIcon(item) {
    const kind = item.kind || "";
    if (item.type === "database" || kind === "database" || kind === "database-globals" || kind === "system-open-go-panel-database") return "database";
    if (item.type === "files" || kind === "files") return "folder";
    const component = item.systemComponent || kind.replace(/^system-/, "").replace(/-/g, "_");
    const icons = {
      open_go_panel: "server", applications: "folder", server_files: "folder",
      caddy: "globe", nginx: "globe", users: "users", system: "settings",
      systemd: "layers", cron: "clock", docker: "box", ssh: "key", firewall: "shield"
    };
    return icons[component] || "settings";
  },
  reportName(item) {
    if (item.kind === "system-open-go-panel") return "Open Go Panel — конфигурация";
    if (item.kind === "system-open-go-panel-database") return "Open Go Panel — SQLite";
    if (item.kind === "database-globals") return "Пользователи и права БД";
    return item.name + (item.databaseName && item.databaseName !== item.name ? " / " + item.databaseName : "");
  },
  duration(ms) {
    const s = Math.max(0, Math.round(Number(ms || 0)/1000));
    return Math.floor(s/60) + " мин " + (s%60) + " с";
  },
  reportDuration(r) { return this.duration(new Date(r.completedAt)-new Date(r.startedAt)); },
  async previewPage(offset, back = false) {
    const b = this.snapshotBrowser;
    if (!b?.preview || this.snapshotBusy) return;
    this.snapshotBusy = true; this.snapshotError = "";
    try {
      const old = b.preview;
      const page = await AppService.PreviewSnapshotFilePage(this.historyProfileId,b.selected,old.path,offset);
      b.preview = {path:old.path,...page,previousOffsets:back ? (old.previousOffsets || []).slice(0,-1) : [...(old.previousOffsets || []),old.offset || 0]};
    } catch(error) { this.snapshotError=this.errorMessage(error); }
    finally { this.snapshotBusy=false; }
  },
  async openSnapshotBrowser(snapshot) {
    this.snapshotBrowser = { run: snapshot, items: [], selected: "", directory: "/", query: "", entries: [], more: false, offset: 0, preview: null, diff: null, compareRun: "", stats: null };
    this.snapshotBusy = true;
    this.snapshotError = "";
    try {
      const manifest = await AppService.GetBackupRunManifest(this.historyProfileId, snapshot.id);
      this.snapshotBrowser.items = (manifest.items || []).filter(item => !item.skipped && item.snapshotId);
      this.snapshotBrowser.selected = this.snapshotBrowser.items[0]?.snapshotId || "";
    } catch (error) { this.snapshotError = this.errorMessage(error); }
    finally { this.snapshotBusy = false; }
    if (this.snapshotBrowser?.selected) await this.loadSnapshotEntries("/");
  },

  async loadSnapshotEntries(directory, append = false) {
    const b = this.snapshotBrowser;
    if (!b?.selected || this.snapshotBusy) return;
    this.snapshotBusy = true;
    this.snapshotError = "";
    if (!append) { b.entries = []; b.offset = 0; b.more = false; b.activeQuery=b.query; b.preview = null; b.diff = null; }
    b.directory = directory;
    try {
      const page = await AppService.BrowseSnapshot(this.historyProfileId, b.selected, directory, b.activeQuery || "", b.offset);
      b.entries = [...b.entries, ...(page.entries || [])];
      b.offset = b.entries.length;
      b.more = page.more;
    } catch (error) { this.snapshotError = this.errorMessage(error); }
    finally { this.snapshotBusy = false; }
  },

  async selectSnapshotItem() {
    const b = this.snapshotBrowser;
    b.query = ""; b.stats = null; b.compareRun = "";
    await this.loadSnapshotEntries("/");
  },

  async openSnapshotEntry(entry) {
    const b = this.snapshotBrowser;
    if (entry.type === "dir") { b.query = ""; await this.loadSnapshotEntries(entry.path); return; }
    if (entry.type !== "file" || this.snapshotBusy) return;
    this.snapshotBusy = true; this.snapshotError = ""; b.preview = null;
    try { b.preview = { path: entry.path, ...await AppService.PreviewSnapshotFile(this.historyProfileId, b.selected, entry.path) }; }
    catch (error) { this.snapshotError = this.errorMessage(error); }
    finally { this.snapshotBusy = false; }
  },

  async exportSnapshotEntry(entry) {
    if (this.snapshotBusy) return;
    this.snapshotBusy = true; this.snapshotError = "";
    try {
      const saved = await AppService.ExportSnapshotEntry(this.historyProfileId, this.snapshotBrowser.selected, entry.path, entry.type === "dir");
      if (saved) this.snapshotBrowser.exported = saved;
    } catch (error) { this.snapshotError = this.errorMessage(error); }
    finally { this.snapshotBusy = false; }
  },

  async compareSnapshotRun() {
    const b = this.snapshotBrowser;
    if (!b.compareRun || this.snapshotBusy) return;
    this.snapshotBusy = true; this.snapshotError = ""; b.diff = null; b.preview = null;
    try {
      const manifest = await AppService.GetBackupRunManifest(this.historyProfileId, b.compareRun);
      const current = b.items.find(item => item.snapshotId === b.selected);
      const previous = (manifest.items || []).find(item => !item.skipped && item.itemId === current.itemId && item.filename === current.filename && (item.sourceFormat || "") === (current.sourceFormat || ""));
      if (!previous) throw new Error("В выбранном запуске нет совместимого компонента.");
      b.diff = await AppService.CompareSnapshots(this.historyProfileId, previous.snapshotId, b.selected);
      b.previousSnapshot = previous.snapshotId;
    } catch (error) { this.snapshotError = this.errorMessage(error); }
    finally { this.snapshotBusy = false; }
  },

  async compareSnapshotFile(change) {
    const b = this.snapshotBrowser;
    if (this.snapshotBusy || change.modifier === "+" || change.modifier === "-") return;
    this.snapshotBusy = true; this.snapshotError = ""; b.preview = null;
    try {
      const before = await AppService.PreviewSnapshotFile(this.historyProfileId, b.previousSnapshot, change.path);
      const after = await AppService.PreviewSnapshotFile(this.historyProfileId, b.selected, change.path);
      b.preview = { path: change.path, ...after, before };
    } catch (error) { this.snapshotError = this.errorMessage(error); }
    finally { this.snapshotBusy = false; }
  },

  async snapshotSize() {
    this.snapshotBusy = true; this.snapshotError = "";
    try { this.snapshotBrowser.stats = await AppService.GetSnapshotStats(this.historyProfileId, this.snapshotBrowser.selected); }
    catch (error) { this.snapshotError = this.errorMessage(error); }
    finally { this.snapshotBusy = false; }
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
      await this.loadOperations();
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

  backupOperations() {
    return (this.operations || []).filter(operation => operation.kind === "backup" || Boolean(operation.backupReport));
  },
  backupOperationCount() {
    return this.backupOperations().filter(operation => operation.status === "success").length;
  },
  latestBackup() {
    return this.backupOperations()[0] || null;
  },
  latestBackupLabel() {
    const operation = this.latestBackup();
    return operation ? this.formatDateTime(operation.startedAt) : "Нет запусков";
  },
  latestBackupStatus() {
    const operation = this.latestBackup();
    if (!operation) return "Создайте первую копию";
    return this.operationStatusLabel(operation.status);
  },
  scheduledProfileCount() {
    return (this.profiles || []).filter(profile => profile.schedule?.enabled).length;
  },
  operationTitle(kind) {
    const labels = { backup: "Резервное копирование", restore: "Восстановление", preflight: "Проверка плана", retention: "Очистка старых копий", integrity: "Проверка целостности", schedule: "Запуск по расписанию" };
    return labels[kind] || kind || "Операция";
  },
  operationStatusLabel(status) {
    const labels = { success: "Успешно", error: "Ошибка", running: "Выполняется", cancelled: "Остановлено" };
    return labels[status] || status || "Неизвестно";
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
    this.deleteConfirmation = { type, id: item.id, name: item.name, storagePath: item.storagePath || "", deleteBackups: false };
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
      let warnings = [];
      if (pending.type === "server") {
        await AppService.DeleteServer(pending.id);
      } else if (pending.type === "profile") {
        warnings = await AppService.DeleteProfile(pending.id, pending.storagePath, pending.deleteBackups);
      } else {
        throw new Error("Неизвестный тип записи для удаления.");
      }

      this.deleteConfirmation = null;
      await this.refresh();
      if (warnings?.length) this.error = [this.error, ...warnings].filter(Boolean).join(" • ");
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
