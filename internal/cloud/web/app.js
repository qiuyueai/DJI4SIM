(() => {
  "use strict";

  const $ = (selector) => document.querySelector(selector);
  const state = {
    csrf: "",
    username: "",
    devices: [],
    selectedId: null,
    detail: null,
    detailSeq: 0,
    loading: false,
    queueing: false,
    pollTimer: null,
    licenseTimer: null,
    licenses: [],
    toastTimer: null,
    quickPending: null,
  };

  const COMMAND_LABELS = {
    auto_mode: "自动模式",
    sms_mode: "短信模式",
    usbnet: "USB 模式切换",
    reboot_module: "重启模块",
    refresh_sms: "刷新短信",
    clear_module_sms: "清空模块旧短信",
    network_check: "检测 4G 出口",
    at: "AT 命令",
    sms_send: "发送短信",
    call_status: "读取通话状态",
    call_dial: "拨打电话",
    call_answer: "接听电话",
    call_hangup: "挂断电话",
    esim_list: "读取 eSIM Profile",
    esim_download: "下载 eSIM Profile",
    esim_delete: "删除 eSIM Profile",
    esim_switch: "启用 eSIM Profile",
    esim_rename: "重命名 eSIM Profile",
    proxy_status: "读取代理状态",
    proxy_on: "启动 Clash 代理",
    proxy_off: "停止 Clash 代理",
    proxy_subscription: "配置 Clash 订阅",
    proxy_subscription_refresh: "刷新 Clash 订阅",
    proxy_subscription_clear: "清除 Clash 订阅",
    wifi_probe: "探测 Wi-Fi 能力",
    auto_takeover_on: "开启全自动接管",
    auto_takeover_off: "关闭全自动接管",
    auto_takeover_status: "读取全自动接管状态",
  };

  const ACTION_ICONS = {
    auto_mode: "⚡",
    sms_mode: "✉️",
    network_check: "📡",
    proxy_status: "🔎",
    wifi_probe: "📶",
    proxy_on: "🛰️",
    proxy_off: "⏹️",
    proxy_subscription: "🔗",
    proxy_subscription_refresh: "🔄",
    proxy_subscription_clear: "🧹",
    refresh_sms: "🔄",
    clear_module_sms: "🧹",
    reboot_module: "♻️",
  };

  const STATUS_LABELS = {
    pending: "排队中",
    dispatched: "已下发",
    done: "已完成",
    error: "失败",
    expired: "已过期",
  };

  const AUTO_TAKEOVER_PHASE_LABELS = {
    disabled: "已关闭",
    applying: "接管中",
    ready: "已接管",
    partial: "部分接管",
    error: "异常",
  };

  const AUTO_TAKEOVER_STEP_LABELS = {
    ok: "完成",
    pending: "等待",
    skipped: "跳过",
    error: "异常",
  };

  const ACTIONS = [
    {
      type: "auto_mode",
      label: "自动模式（短信 + 4G）",
      style: "primary",
      icon: ACTION_ICONS.auto_mode,
      confirm: "确认让设备切换到自动模式（短信 URC + 4G ECM）？",
    },
    {
      type: "sms_mode",
      label: "短信模式（仅 AT）",
      style: "secondary",
      icon: ACTION_ICONS.sms_mode,
      confirm: "确认切换到短信模式？切换后 4G ECM 上网会暂时中断。",
    },
    { type: "network_check", label: "检测 4G 出口", style: "secondary", icon: ACTION_ICONS.network_check },
    { type: "proxy_status", label: "读取 Clash 状态", style: "secondary", icon: ACTION_ICONS.proxy_status },
    { type: "wifi_probe", label: "探测 Wi-Fi", style: "secondary", icon: ACTION_ICONS.wifi_probe },
    { type: "refresh_sms", label: "刷新短信", style: "secondary", icon: ACTION_ICONS.refresh_sms },
    {
      type: "clear_module_sms",
      label: "清空旧短信",
      style: "danger",
      icon: ACTION_ICONS.clear_module_sms,
      confirm: "确认清空模块短信存储中的旧短信？此操作不可恢复。",
    },
    {
      type: "reboot_module",
      label: "重启模块",
      style: "danger",
      icon: ACTION_ICONS.reboot_module,
      confirm: "确认重启模块？USB 会短暂断开。",
    },
  ];

  function formatTime(value) {
    if (!value) return "--";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "--";
    return date.toLocaleString();
  }

  function formatRelative(value) {
    if (!value) return "--";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "--";
    const seconds = Math.max(0, Math.round((Date.now() - date.getTime()) / 1000));
    if (seconds < 60) return `${seconds} 秒前`;
    if (seconds < 3600) return `${Math.round(seconds / 60)} 分钟前`;
    if (seconds < 86400) return `${Math.round(seconds / 3600)} 小时前`;
    return formatTime(value);
  }

  function formatBytes(value) {
    const number = Number(value);
    if (!Number.isFinite(number) || number < 0) return "--";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let scaled = number;
    let index = 0;
    while (scaled >= 1024 && index < units.length - 1) {
      scaled /= 1024;
      index += 1;
    }
    return `${scaled >= 100 || index === 0 ? scaled.toFixed(0) : scaled.toFixed(1)} ${units[index]}`;
  }

  function formatWorkMode(value) {
    switch (Number(value)) {
      case 0: return "短信模式";
      case 1: return "自动模式";
      case 2: return "实验模式 2";
      case 3: return "实验模式 3";
      default: return "--";
    }
  }

  function signalTone(value) {
    const number = Number(value);
    if (!Number.isFinite(number)) return "";
    if (number >= -65) return "tone-ok";
    if (number >= -85) return "tone-warn";
    return "tone-bad";
  }

  function makeElement(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function setCloudSwitch(button, checked, disabled, busy, label) {
    if (!button) return;
    button.setAttribute("aria-checked", String(Boolean(checked)));
    button.disabled = Boolean(disabled || busy);
    button.setAttribute("aria-busy", String(Boolean(busy)));
    button.classList.toggle("loading", Boolean(busy));
    if (label) button.setAttribute("aria-label", label);
  }

  function telemetryOf(device) {
    return device && device.telemetry && typeof device.telemetry === "object" ? device.telemetry : {};
  }

  function commandLabel(command) {
    return COMMAND_LABELS[command.type] || command.type || "未知命令";
  }

  function commandTitle(command) {
    const base = commandLabel(command);
    const args = command.args || {};
    if (command.type === "at" && args.command) return `${base}：${args.command}`;
    if (command.type === "sms_send" && args.phone) return `${base}：${args.phone}`;
    if (command.type === "call_dial" && args.number) return `${base}：${args.number}`;
    if (command.type === "esim_download" && args.smdp) return `${base}：${args.smdp}`;
    if (command.type === "esim_delete" && args.iccid) return `${base}：${args.iccid}`;
    if (command.type === "esim_switch" && args.iccid) return `${base}：${args.iccid}`;
    if (command.type === "esim_rename" && args.iccid) return `${base}：${args.iccid}`;
    if (command.type === "usbnet" && args.mode !== undefined) return `${base}（模式 ${args.mode}）`;
    if (command.type === "proxy_subscription" && args.url) { try { return `${base}：${new URL(args.url).host}`; } catch { return base; } }
    return base;
  }

  function toast(message, tone = "") {
    const node = $("#toast");
    node.textContent = message;
    node.className = `toast${tone ? ` ${tone}` : ""}`;
    node.hidden = false;
    window.clearTimeout(state.toastTimer);
    state.toastTimer = window.setTimeout(() => {
      node.hidden = true;
    }, 3600);
  }

  async function api(path, options = {}) {
    const method = (options.method || "GET").toUpperCase();
    const headers = new Headers(options.headers || {});
    if (options.body && !headers.has("Content-Type")) {
      headers.set("Content-Type", "application/json");
    }
    if (state.csrf && method !== "GET" && method !== "HEAD") {
      headers.set("X-CSRF-Token", state.csrf);
    }
    const response = await fetch(path, {
      ...options,
      method,
      headers,
      credentials: "same-origin",
    });
    const text = await response.text();
    let data = {};
    if (text) {
      try {
        data = JSON.parse(text);
      } catch (_) {
        data = {};
      }
    }
    if (!response.ok) {
      const error = new Error(data.error || `HTTP ${response.status}`);
      error.status = response.status;
      if (response.status === 401 && path !== "/api/login") {
        handleUnauthorized();
      }
      throw error;
    }
    return data;
  }

  function stopPolling() {
    if (state.pollTimer) {
      window.clearInterval(state.pollTimer);
      state.pollTimer = null;
    }
    if (state.licenseTimer) {
      window.clearInterval(state.licenseTimer);
      state.licenseTimer = null;
    }
  }

  function handleUnauthorized() {
    const wasDashboard = !$("#dashboard").hidden;
    state.csrf = "";
    state.username = "";
    state.loading = false;
    state.queueing = false;
    state.detailSeq += 1;
    stopPolling();
    if (wasDashboard) toast("登录已过期，请重新登录", "error");
    showLogin();
  }

  function showLogin(message = "") {
    stopPolling();
    $("#boot-view").hidden = true;
    $("#dashboard").hidden = true;
    $("#login-view").hidden = false;
    $("#session-bar").hidden = true;
    $("#login-pass").value = "";
    const error = $("#login-error");
    error.hidden = !message;
    error.textContent = message;
    document.title = "登录 · DJI4SIM Cloud";
  }

  function showDashboard() {
    $("#boot-view").hidden = true;
    $("#login-view").hidden = true;
    $("#dashboard").hidden = false;
    $("#session-bar").hidden = false;
    $("#session-user").textContent = state.username;
    $("#login-error").hidden = true;
    document.title = "DJI4SIM Cloud";
  }

  function licenseForCode(code) {
    const normalized = String(code || "").trim();
    if (!normalized) return null;
    return (state.licenses || []).find((record) => String(record.device_code || "").trim() === normalized) || null;
  }

  function deviceDisplayMeta(device) {
    const summary = device.summary || {};
    const code = String(device.device_code || summary.device_code || "").trim();
    const license = licenseForCode(code);
    const name = (license && license.label) || device.name || device.id;
    const phone = device.phone_number || summary.phone_number || "";
    return { code, license, name, phone };
  }

  function renderDeviceList() {
    const list = $("#device-list");
    const empty = $("#no-device");
    const count = $("#device-count");
    list.replaceChildren();
    if (count) count.textContent = state.devices.length ? state.devices.length + " 台" : "";
    if (!state.devices.length) {
      empty.hidden = false;
      return;
    }
    empty.hidden = true;
    for (const device of state.devices) {
      const button = makeElement("button", "device-item");
      button.type = "button";
      button.dataset.deviceId = device.id;
      if (device.id === state.selectedId) button.classList.add("active");
      const summary = device.summary || {};
      const hasLocalError = Boolean(summary.local_error || (summary.errors && Object.keys(summary.errors).length));
      let dotClass = "dot";
      if (device.online) dotClass += (hasLocalError || device.authorized === false) ? " warn" : " ok";
      else dotClass += " bad";
      const dot = makeElement("span", dotClass);
      dot.setAttribute("aria-hidden", "true");
      const copy = makeElement("span", "device-copy");
      const meta = deviceDisplayMeta(device);
      copy.append(makeElement("strong", "", meta.name));
      const detail = [];
      if (meta.code) detail.push(meta.code);
      else detail.push(device.id);
      if (device.authorized === false) detail.push("未授权");
      if (meta.phone) detail.push(meta.phone);
      if (summary.operator) detail.push(summary.operator);
      if (summary.signal_dbm !== undefined && summary.signal_dbm !== null) detail.push(summary.signal_dbm + " dBm");
      copy.append(makeElement("small", "", detail.join(" · ")));
      button.append(dot, copy);
      button.addEventListener("click", () => selectDevice(device.id));
      list.append(button);
    }
  }

  function renderDeviceVisibility() {
    const hasDetail = Boolean(state.detail);
    $("#device-view").hidden = !hasDetail;
    $("#no-device-selected").hidden = hasDetail;
    if (!hasDetail) {
      $("#no-device-selected p").textContent = state.devices.length
        ? "选择左侧设备查看状态"
        : "还没有设备接入";
    }
  }

  function selectDevice(id) {
    if (!id) return;
    if (id === state.selectedId && state.detail) return;
    state.selectedId = id;
    state.detail = null;
    state.quickPending = null;
    renderDeviceList();
    renderDeviceVisibility();
    $("#no-device-selected p").textContent = "正在读取设备状态...";
    void loadDetail(id);
  }

  async function loadDetail(id) {
    if (!id) return;
    const sequence = ++state.detailSeq;
    try {
      const result = await api(`/api/devices/${encodeURIComponent(id)}`);
      if (sequence !== state.detailSeq || state.selectedId !== id) return;
      state.detail = result.device;
      renderDetail();
      renderDeviceVisibility();
    } catch (error) {
      if (error.status === 401 || sequence !== state.detailSeq || state.selectedId !== id) return;
      state.detail = null;
      renderDeviceVisibility();
      toast(`读取设备失败：${error.message}`, "error");
    }
  }

  async function refreshAll() {
    if (state.loading || $("#dashboard").hidden) return;
    state.loading = true;
    try {
      const result = await api("/api/devices");
      state.devices = Array.isArray(result.devices) ? result.devices : [];
      if (!state.devices.length) {
        state.selectedId = null;
        state.detail = null;
        state.detailSeq += 1;
        renderDeviceList();
        renderDeviceVisibility();
      } else {
        if (!state.selectedId || !state.devices.some((device) => device.id === state.selectedId)) {
          state.selectedId = state.devices[0].id;
        }
        renderDeviceList();
        if (!state.detail || state.detail.id !== state.selectedId) {
          $("#device-view").hidden = true;
          $("#no-device-selected").hidden = false;
          $("#no-device-selected p").textContent = "正在读取设备状态...";
        }
        await loadDetail(state.selectedId);
        renderDeviceVisibility();
      }
      $("#refresh-state").textContent = `更新于 ${new Date().toLocaleTimeString()}`;
    } catch (error) {
      if (error.status !== 401) {
        $("#refresh-state").textContent = "刷新失败";
      }
    } finally {
      state.loading = false;
    }
  }

  function makeStat(label, value, tone = "") {
    const stat = makeElement("div", "stat");
    stat.append(makeElement("span", "stat-label", label));
    stat.append(makeElement("span", `stat-value${tone ? ` ${tone}` : ""}`, value));
    return stat;
  }

  function renderHealthNote(device, telemetry) {
    const notes = [];
    if (!device.online) notes.push(`设备离线，最后上报：${formatTime(device.last_seen)}`);
    if (device.authorized === false) {
      const reason = device.authorization_reason ? `（${device.authorization_reason}）` : "";
      notes.push(`未授权：仅可使用上网功能${reason}。请在下方“设备授权”中添加设备码，并等待设备完成握手。`);
    }
    if (telemetry.local_error) notes.push(`设备端本机接口错误：${telemetry.local_error}`);
    if (telemetry.errors && typeof telemetry.errors === "object") {
      const entries = Object.entries(telemetry.errors).filter(([, value]) => value);
      if (entries.length) {
        notes.push(`局部接口错误：${entries.map(([key, value]) => `${key}: ${value}`).join("；")}`);
      }
    }
    if (telemetry.health && telemetry.health.ok === false) notes.push("本机 DJI4SIM 健康检查失败");
    const note = $("#health-note");
    note.hidden = !notes.length;
    note.textContent = notes.join(" ");
  }

  function renderStats(device, telemetry) {
    const grid = $("#stat-grid");
    grid.replaceChildren();
    const status = telemetry.status || {};
    const network = telemetry.network || {};
    const traffic = telemetry.traffic || {};
    const smsStatus = telemetry.sms_status || {};
    const health = telemetry.health || {};
    const usbnet = status.usbnet_mode !== undefined ? status.usbnet_mode : network.usbnet_mode;
    const defaultRoute = network.default_route || {};
    const healthLabel = health.ok === true ? "正常" : health.ok === false ? "异常" : "未上报";
    const healthTone = health.ok === true ? "tone-ok" : health.ok === false ? "tone-bad" : "tone-muted";
    const deviceCode = device.device_code || status.imei || "--";
    const phoneNumber = device.phone_number || status.phone_number || "--";
    const licenseExpires = device.license_expires_at ? formatTime(device.license_expires_at) : "--";
    grid.append(
      makeStat("授权状态", device.authorized ? "已授权" : "未授权", device.authorized ? "tone-ok" : "tone-bad"),
      makeStat("设备码", deviceCode),
      makeStat("本机号码", phoneNumber),
      makeStat("授权到期", licenseExpires),
      makeStat("本机 DJI4SIM", healthLabel, healthTone),
      makeStat("运营商", status.operator || "--"),
      makeStat(
        "信号",
        status.signal_dbm !== undefined && status.signal_dbm !== null ? `${status.signal_dbm} dBm` : "--",
        signalTone(status.signal_dbm),
      ),
      makeStat(
        "网络",
        status.network_mode ? `${status.network_mode}${status.network_duplex ? ` / ${status.network_duplex}` : ""}` : "--",
      ),
      makeStat("工作模式", formatWorkMode(usbnet), Number(usbnet) === 1 ? "tone-ok" : Number(usbnet) === 0 ? "tone-warn" : "tone-muted"),
      makeStat("SIM / 附着", `${status.sim_inserted ? "SIM 已插入" : "SIM 未就绪"} · ${status.ps_attached ? "PS 已附着" : "PS 未附着"}`),
      makeStat("短信缓存", smsStatus.count !== undefined ? `${smsStatus.count} 条` : "--"),
      makeStat("本次总流量", formatBytes(traffic.session_total_bytes)),
      makeStat(
        "默认出口",
        defaultRoute.interface ? `${defaultRoute.interface} → ${defaultRoute.gateway || "--"}` : "--",
      ),
      makeStat("模块串口", health.port || "--"),
      makeStat("固件", status.firmware || "--"),
    );
  }

  function renderSMS(telemetry) {
    const list = $("#sms-list");
    const empty = $("#sms-empty");
    list.replaceChildren();
    let messages = Array.isArray(telemetry.sms) ? telemetry.sms.slice() : [];
    messages.sort((left, right) => {
      const leftTime = new Date(left.timestamp || 0).getTime() || 0;
      const rightTime = new Date(right.timestamp || 0).getTime() || 0;
      return rightTime - leftTime;
    });
    messages = messages.slice(0, 50);
    $("#sms-count").textContent = `${messages.length} 条`;
    empty.hidden = messages.length > 0;
    for (const message of messages) {
      const item = makeElement("article", "sms-item");
      const head = makeElement("div", "sms-item-head");
      head.append(makeElement("span", "sms-sender", message.sender || "未知号码"));
      head.append(makeElement("span", "", formatTime(message.timestamp)));
      item.append(head);
      item.append(makeElement("p", "sms-content", message.content || ""));
      list.append(item);
    }
  }

  function renderDeviceInfo(device, telemetry) {
    const grid = $("#device-info-grid");
    const updated = $("#device-info-updated");
    if (!grid) return;
    const info = telemetry.device_info && typeof telemetry.device_info === "object" ? telemetry.device_info : null;
    if (!info) {
      grid.replaceChildren(
        makeStat("设备信息", "等待设备上报", "tone-muted"),
        makeStat("设备签名", device.agent_key_bound ? "已绑定" : "未绑定", device.agent_key_bound ? "tone-ok" : "tone-warn"),
        makeStat("密钥指纹", device.agent_key_fingerprint || "--"),
      );
      if (updated) updated.textContent = "";
      return;
    }
    const host = info.host && typeof info.host === "object" ? info.host : {};
    const proxy = info.proxy && typeof info.proxy === "object" ? info.proxy : {};
    const wifi = info.wifi && typeof info.wifi === "object" ? info.wifi : {};
    const wifiHost = wifi.host && typeof wifi.host === "object" ? wifi.host : {};
    const wifiModule = wifi.module && typeof wifi.module === "object" ? wifi.module : null;
    const auto = info.auto_takeover && typeof info.auto_takeover === "object" ? info.auto_takeover : {};
    const proxyText = proxy.running ? "运行中" : "已停止";
    const proxyTone = proxy.running ? "tone-ok" : "tone-muted";
    const wifiHostText = wifiHost.available ? (wifiHost.adapter || "可用") : "不可用";
    const wifiModuleText = wifiModule ? (wifiModule.supported ? "命令可用" : "不支持") : "未探测";
    const keyText = device.agent_key_bound ? "已绑定" : "未绑定";
    const keyTone = device.agent_key_bound ? "tone-ok" : "tone-warn";
    grid.replaceChildren(
      makeStat("主机", host.hostname || "--"),
      makeStat("系统", `${host.os || "--"} / ${host.arch || "--"}`),
      makeStat("本机界面", host.local_ui || "--"),
      makeStat("Clash 代理", proxyText, proxyTone),
      makeStat("代理模式", proxy.config_tun ? "TUN" : "未启用 TUN"),
      makeStat("主机 Wi-Fi", wifiHostText),
      makeStat("模块 Wi-Fi", wifiModuleText),
      makeStat("设备签名", keyText, keyTone),
      makeStat("密钥指纹", device.agent_key_fingerprint || "--"),
      makeStat("运行时长", `${Math.floor(Number(host.uptime_seconds || 0) / 60)} 分钟`),
      makeStat(
        "全自动接管",
        auto.enabled
          ? (AUTO_TAKEOVER_PHASE_LABELS[auto.phase] || "已开启")
          : "已关闭",
        auto.enabled && auto.phase === "ready" ? "tone-ok" : auto.enabled ? "tone-warn" : "tone-muted",
      ),
    );
    if (updated) {
      updated.textContent = telemetry.collected_at ? `上报 ${formatRelative(telemetry.collected_at)}` : "";
    }
  }

  function renderTakeoverSteps(steps) {
    const box = $("#takeover-steps");
    if (!box) return;
    const items = Array.isArray(steps) ? steps : [];
    box.hidden = !items.length;
    box.replaceChildren(...items.map((item) => {
      const row = makeElement("div", `takeover-step ${item.status || "pending"}`);
      const dot = makeElement("span", "takeover-step-dot");
      dot.setAttribute("aria-hidden", "true");
      const copy = makeElement("div", "takeover-step-copy");
      copy.append(
        makeElement("strong", "", item.label || item.key || "步骤"),
        makeElement("small", "", item.detail || ""),
      );
      row.append(
        dot,
        copy,
        makeElement("span", "takeover-step-state", AUTO_TAKEOVER_STEP_LABELS[item.status] || item.status || "等待"),
      );
      return row;
    }));
  }

  function quickPendingFailure(device, pending) {
    if (!pending) return false;
    const types = pending.kind === "takeover"
      ? ["auto_takeover_on", "auto_takeover_off"]
      : ["proxy_on", "proxy_off"];
    for (const type of types) {
      const command = latestCommand(device, type);
      if (!command) continue;
      const created = new Date(command.created_at || 0).getTime();
      if (created < pending.at - 8000) continue;
      if (command.status === "error" || command.status === "expired") return true;
    }
    return false;
  }

  function renderQuickControls(device, telemetry) {
    const toggleTakeover = $("#takeover-toggle");
    const toggleProxy = $("#proxy-toggle");
    if (!toggleTakeover || !toggleProxy) return;
    const info = telemetry.device_info && typeof telemetry.device_info === "object" ? telemetry.device_info : {};
    const auto = info.auto_takeover && typeof info.auto_takeover === "object" ? info.auto_takeover : null;
    const proxy = info.proxy && typeof info.proxy === "object" ? info.proxy : null;
    const controllable = Boolean(device.online && device.authorized !== false);

    if (state.quickPending && Date.now() - state.quickPending.at > 20000) {
      state.quickPending = null;
    }
    if (state.quickPending && quickPendingFailure(device, state.quickPending)) {
      state.quickPending = null;
    }
    if (state.quickPending && auto && state.quickPending.kind === "takeover"
      && Boolean(auto.enabled) === state.quickPending.desired) {
      state.quickPending = null;
    }
    if (state.quickPending && proxy && state.quickPending.kind === "proxy"
      && Boolean(proxy.running) === state.quickPending.desired) {
      state.quickPending = null;
    }
    const pending = state.quickPending;
    const anyPending = Boolean(pending);
    const autoEnabled = Boolean(auto && auto.enabled);
    const proxyRunning = Boolean(proxy && proxy.running);

    const takeoverLabel = $("#takeover-state");
    const takeoverDetail = $("#takeover-detail");
    const takeoverPending = pending && pending.kind === "takeover";
    let takeoverStateText = "未上报";
    let takeoverTone = "tone-muted";
    if (auto) {
      const phase = auto.phase || (autoEnabled ? "applying" : "disabled");
      takeoverStateText = AUTO_TAKEOVER_PHASE_LABELS[phase] || phase;
      takeoverTone = autoEnabled ? (phase === "ready" ? "on" : "warn") : "off";
      if (takeoverPending) {
        takeoverStateText = "下发中…";
        takeoverTone = "busy";
      }
      if (takeoverDetail) {
        takeoverDetail.textContent = takeoverPending
          ? "指令已下发，等待设备端执行..."
          : (auto.message || (autoEnabled ? "全自动接管正在保持网络状态。" : "开启后自动切到 4G 自动模式，并保持已配置的 TUN 代理运行。"));
        if (!takeoverPending && auto.last_error && !takeoverDetail.textContent.includes(auto.last_error)) {
          takeoverDetail.textContent += ` · ${auto.last_error}`;
        }
      }
    } else if (takeoverDetail) {
      takeoverDetail.textContent = "等待设备端 1.1.0 上报全自动接管状态。";
    }
    setCloudSwitch(
      toggleTakeover,
      takeoverPending ? pending.desired : autoEnabled,
      !controllable || !auto || (anyPending && !takeoverPending),
      Boolean(takeoverPending),
      "全自动接管模式",
    );
    if (takeoverLabel) {
      takeoverLabel.textContent = takeoverStateText;
      takeoverLabel.className = `state-pill ${takeoverTone}`;
    }
    const showSteps = Boolean(auto) && (takeoverPending ? pending.desired : autoEnabled);
    renderTakeoverSteps(showSteps ? auto.steps : []);

    const proxyLabel = $("#proxy-quick-state");
    const proxyDetail = $("#proxy-quick-detail");
    const proxyPending = pending && pending.kind === "proxy";
    let proxyStateText = "未上报";
    let proxyTone = "tone-muted";
    let proxyCanToggle = false;
    if (proxy) {
      proxyCanToggle = Boolean(proxy.supported && proxy.binary_found && proxy.config_exists);
      if (autoEnabled && proxy.config_tun) proxyCanToggle = false;
      proxyStateText = proxyRunning ? "运行中" : "已停止";
      proxyTone = proxyRunning ? "on" : "off";
      if (!proxy.supported) {
        proxyStateText = "不可用";
        proxyTone = "warn";
      } else if (!proxy.binary_found) {
        proxyStateText = "核心缺失";
        proxyTone = "warn";
      } else if (!proxy.config_exists) {
        proxyStateText = "配置缺失";
        proxyTone = "warn";
      } else if (autoEnabled && proxy.config_tun) {
        proxyStateText = proxyRunning ? "接管中" : "等待接管";
        proxyTone = "warn";
      }
      if (proxyPending) {
        proxyStateText = "下发中…";
        proxyTone = "busy";
      }
      if (proxyDetail) {
        if (proxyPending) {
          proxyDetail.textContent = "指令已下发，等待设备端执行...";
        } else if (autoEnabled && proxy.config_tun) {
          proxyDetail.textContent = "全自动接管会保持 TUN 代理运行；关闭接管后可手动停止。";
        } else if (proxy.config_tun) {
          proxyDetail.textContent = "配置启用 TUN；启动后会接管设备全部流量。";
        } else {
          proxyDetail.textContent = "配置未启用 TUN；只开放本地代理端口。";
        }
        if (!proxyPending && proxy.last_error && !proxyDetail.textContent.includes(proxy.last_error)) {
          proxyDetail.textContent += ` · ${proxy.last_error}`;
        }
      }
    } else if (proxyDetail) {
      proxyDetail.textContent = "等待设备端上报 Clash 代理状态。";
    }
    setCloudSwitch(
      toggleProxy,
      proxyPending ? pending.desired : proxyRunning,
      !controllable || !proxy || !proxyCanToggle || (anyPending && !proxyPending),
      Boolean(proxyPending),
      "Clash 源头代理",
    );
    if (proxyLabel) {
      proxyLabel.textContent = proxyStateText;
      proxyLabel.className = `state-pill ${proxyTone}`;
    }
    renderSubscriptionControls(device, telemetry, controllable);
  }

  function renderSubscriptionControls(device, telemetry, controllable) {
    const form = $("#proxy-sub-form");
    if (!form) return;
    const info = telemetry.device_info && typeof telemetry.device_info === "object" ? telemetry.device_info : {};
    const sub = info.subscription && typeof info.subscription === "object" ? info.subscription : null;
    const stateLabel = $("#proxy-sub-state");
    const summary = $("#proxy-sub-summary");
    const urlInput = $("#proxy-sub-url");
    const interval = $("#proxy-sub-interval");
    const disabled = !controllable;
    if (stateLabel) {
      stateLabel.textContent = !sub ? "未上报" : (sub.has_url ? (sub.last_error ? "更新失败" : "已配置") : "未配置");
    }
    if (sub && interval && document.activeElement !== interval) interval.value = String(sub.interval_minutes || 60);
    if (urlInput && sub && sub.has_url && urlInput.value.trim() === "" && document.activeElement !== urlInput) {
      urlInput.value = "(已保存，不回显)";
    }
    if (summary) {
      if (!sub) summary.textContent = "等待设备端上报 Clash 订阅状态。";
      else if (!sub.has_url) summary.textContent = "尚未配置订阅；填写 Clash/mihomo 订阅链接后设备会下载并定时更新。";
      else {
        const parts = [`订阅主机 ${sub.url_host || "--"}`];
        parts.push(`每 ${sub.interval_minutes || 10} 分钟自动更新${sub.auto_update ? "" : "（已关闭）"}`);
        if (sub.updated_at) parts.push(`最近更新 ${formatRelative(sub.updated_at)}`);
        if (sub.last_error) parts.push(`错误：${sub.last_error}`);
        summary.textContent = parts.join(" · ");
      }
    }
    for (const node of form.querySelectorAll("input, button")) node.disabled = disabled;
  }


  function renderActions(online, takeoverEnabled = false) {
    const grid = $("#action-grid");
    const signature = `${online}|${takeoverEnabled}|${ACTIONS.map((action) => `${action.type}:${action.label}:${action.style || ""}`).join("|")}`;
    if (grid.dataset.signature === signature) return;
    grid.dataset.signature = signature;
    grid.replaceChildren();
    for (const action of ACTIONS) {
      const button = makeElement("button", `btn ${action.style || "secondary"} small`);
      button.type = "button";
      const blocked = takeoverEnabled && action.type === "sms_mode";
      button.disabled = !online || blocked;
      if (blocked) button.title = "全自动接管模式已开启；关闭接管后可切到短信模式";
      const icon = makeElement("span", "action-icon", action.icon || "•");
      icon.setAttribute("aria-hidden", "true");
      button.append(icon, makeElement("span", "action-label", action.label));
      button.addEventListener("click", () => {
        void queueCommand(action.type, undefined, action.confirm);
      });
      grid.append(button);
    }
  }

  function renderCommands(device) {
    const list = $("#command-list");
    const empty = $("#commands-empty");
    list.replaceChildren();
    const commands = Array.isArray(device.commands) ? device.commands.slice(0, 80) : [];
    empty.hidden = commands.length > 0;
    for (const command of commands) {
      const item = makeElement("article", "command-item");
      const head = makeElement("div", "command-item-head");
      const title = makeElement("span", "command-title", commandTitle(command));
      const status = makeElement(
        "span",
        `status-pill${command.status ? ` status-${command.status}` : ""}`,
        STATUS_LABELS[command.status] || command.status || "未知",
      );
      head.append(title, status);
      item.append(head);
      const meta = [`${formatTime(command.created_at)}`];
      if (command.requested_by) meta.push(`操作者 ${command.requested_by}`);
      if (command.completed_at) meta.push(`完成 ${formatTime(command.completed_at)}`);
      item.append(makeElement("div", "command-meta", meta.join(" · ")));
      if (command.output) {
        item.append(makeElement("pre", "command-output", command.output));
      }
      if (command.error) {
        item.append(makeElement("pre", "command-output", `错误：${command.error}`));
      }
      list.append(item);
    }
  }

  function latestCommand(device, type) {
    const commands = Array.isArray(device.commands)
      ? device.commands.filter((command) => command.type === type)
      : [];
    commands.sort((a, b) => new Date(b.created_at || 0) - new Date(a.created_at || 0));
    return commands[0] || null;
  }

  function renderESIMProfiles(device) {
    const box = $("#esim-profiles");
    if (!box) return;
    box.replaceChildren();
    const command = latestCommand(device, "esim_list");
    if (!command) {
      box.append(makeElement("p", "hint", "点击“读取 eSIM”后，这里显示已安装的 Profile。"));
      return;
    }
    if (command.status === "pending" || command.status === "dispatched") {
      box.append(makeElement("p", "hint", "正在读取 eSIM Profile..."));
      return;
    }
    if (command.status !== "done") {
      box.append(makeElement("p", "hint", command.error || "读取 eSIM 失败"));
      return;
    }
    let data;
    try {
      data = JSON.parse(command.output || "{}");
    } catch {
      box.append(makeElement("p", "hint", "无法解析 eSIM 读取结果，请查看命令记录。"));
      return;
    }
    if (data.card_type === "physical_sim") {
      box.append(makeElement("p", "hint", data.message || "当前卡片为实体 SIM，不存在 eUICC Profile。"));
      return;
    }
    const profiles = [];
    for (const group of Array.isArray(data.profiles) ? data.profiles : []) {
      for (const profile of Array.isArray(group.profiles) ? group.profiles : []) {
        profiles.push({ ...profile, aid: group.aid_hex || "" });
      }
    }
    if (profiles.length === 0) {
      box.append(makeElement("p", "hint", "未读取到已安装的 Profile。"));
      return;
    }
    for (const profile of profiles) {
      const row = makeElement("div", "esim-profile");
      const head = makeElement("div", "esim-profile-head");
      head.append(makeElement(
        "span",
        "esim-profile-name",
        profile.name || profile.service_provider_name || "未命名 Profile",
      ));
      const deleteButton = makeElement("button", "btn danger small", "删除");
      deleteButton.type = "button";
      deleteButton.addEventListener("click", () => {
        const args = { iccid: profile.iccid };
        if (profile.aid) args.aid = profile.aid;
        void queueCommand(
          "esim_delete",
          args,
          `确认删除 Profile ${profile.name || profile.iccid}？此操作通常不可撤销。`,
        );
      });
      head.append(deleteButton);
      row.append(head);
      const meta = [];
      if (profile.iccid) meta.push(`ICCID ${profile.iccid}`);
      if (profile.service_provider_name) meta.push(profile.service_provider_name);
      if (profile.state_text) meta.push(profile.state_text);
      row.append(makeElement("div", "esim-profile-meta", meta.join(" · ")));
      box.append(row);
    }
  }

  function setRemoteFormsDisabled(disabled) {
    for (const node of document.querySelectorAll("form.remote-form input, form.remote-form button, form.remote-form select, form.remote-form textarea")) {
      node.disabled = disabled;
    }
  }

  function renderDetail() {
    const device = state.detail;
    if (!device) return;
    const telemetry = device.telemetry && typeof device.telemetry === "object" ? device.telemetry : {};
    const summary = device.summary || {};
    const hasLocalError = Boolean(telemetry.local_error || (telemetry.errors && Object.keys(telemetry.errors).length));
    let dotClass = "dot";
    if (device.online) dotClass += (hasLocalError || device.authorized === false) ? " warn" : " ok";
    else dotClass += " bad";

    const header = $("#device-header");
    header.replaceChildren();
    const title = document.createElement("div");
    title.append(makeElement("p", "eyebrow", "DEVICE"));
    const meta = deviceDisplayMeta(device);
    title.append(makeElement("h1", "", meta.name));
    title.append(makeElement("p", "device-id", [meta.code, device.id].filter(Boolean).join(" · ")));
    const side = makeElement("div", "device-header-side");
    const online = makeElement("span", "online-label");
    online.append(makeElement("span", dotClass));
    online.append(makeElement("span", "", device.online ? "在线" : "离线"));
    side.append(online);
    side.append(makeElement(
      "span",
      `status-pill ${device.authorized ? "status-done" : "status-error"}`,
      device.authorized ? "已授权" : "未授权",
    ));
    side.append(makeElement("span", "", `最后上报：${formatRelative(device.last_seen)}`));
    if (device.last_handshake_at) side.append(makeElement("span", "", `最近握手：${formatRelative(device.last_handshake_at)}`));
    if (device.agent_version) side.append(makeElement("span", "", `代理 ${device.agent_version}`));
    header.append(title, side);

    renderHealthNote(device, telemetry);
    renderStats(device, telemetry);
    renderQuickControls(device, telemetry);
    renderDeviceInfo(device, telemetry);
    renderSMS(telemetry);
    const autoInfo = telemetry.device_info && telemetry.device_info.auto_takeover;
    const takeoverForActions = Boolean(
      (autoInfo && autoInfo.enabled)
      || (state.quickPending && state.quickPending.kind === "takeover" && state.quickPending.desired),
    );
    renderActions(
      Boolean(device.online && device.authorized),
      takeoverForActions,
    );
    renderCommands(device);
    renderESIMProfiles(device);
    setRemoteFormsDisabled(!device.online || device.authorized === false);
    $("#raw-telemetry").textContent = JSON.stringify(telemetry, null, 2);
  }

  async function loadLicenses(showError = false) {
    try {
      const result = await api("/api/licenses");
      state.licenses = Array.isArray(result.licenses) ? result.licenses : [];
      renderLicenseList();
    } catch (error) {
      if (error.status !== 401 && showError) {
        toast(`读取授权列表失败：${error.message}`, "error");
      }
    }
  }

  function licenseDateValue(value) {
    if (!value) return "";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, "0");
    const day = String(date.getDate()).padStart(2, "0");
    return `${year}-${month}-${day}`;
  }

  function renderLicenseList() {
    const list = $("#license-list");
    const empty = $("#license-empty");
    list.replaceChildren();
    const records = state.licenses.slice().sort((left, right) =>
      String(left.device_code || "").localeCompare(String(right.device_code || "")));
    $("#license-count").textContent = `${records.length} 个设备码`;
    empty.hidden = records.length > 0;
    for (const record of records) {
      const item = makeElement("article", "license-item");
      const head = makeElement("div", "license-item-head");
      head.append(makeElement("span", "license-code", record.device_code || "--"));
      head.append(makeElement(
        "span",
        `status-pill ${record.active ? "status-done" : "status-error"}`,
        record.active ? "有效" : "未生效",
      ));
      item.append(head);
      if (record.label) item.append(makeElement("div", "license-label", record.label));
      if (record.notes) item.append(makeElement("div", "license-label", record.notes));
      const meta = [record.enabled ? "已启用" : "已停用"];
      meta.push(record.expires_at ? `到期 ${formatTime(record.expires_at)}` : "长期有效");
      item.append(makeElement("div", "license-meta", meta.join(" · ")));
      if (!record.active && record.reason) {
        item.append(makeElement("div", "license-meta license-reason", record.reason));
      }
      const actions = makeElement("div", "license-actions");
      const edit = makeElement("button", "btn ghost small", "编辑");
      edit.type = "button";
      edit.addEventListener("click", () => fillLicenseForm(record));
      const remove = makeElement("button", "btn danger small", "删除");
      remove.type = "button";
      remove.addEventListener("click", () => {
        void deleteLicense(record);
      });
      actions.append(edit, remove);
      item.append(actions);
      list.append(item);
    }
  }

  function fillLicenseForm(record) {
    $("#license-code").value = record.device_code || "";
    $("#license-label").value = record.label || "";
    $("#license-enabled").checked = record.enabled !== false;
    $("#license-expires").value = licenseDateValue(record.expires_at);
    $("#license-form-error").hidden = true;
  }

  function clearLicenseForm() {
    $("#license-form").reset();
    $("#license-enabled").checked = true;
    $("#license-form-error").hidden = true;
  }

  function fillCurrentDeviceLicense() {
    if (!state.detail) {
      toast("请先选择设备", "error");
      return;
    }
    const status = (state.detail.telemetry && state.detail.telemetry.status) || {};
    const code = state.detail.device_code || status.imei || "";
    if (!code) {
      toast("当前设备还没有上报设备码，请等待设备完成握手", "error");
      return;
    }
    $("#license-code").value = code;
    $("#license-label").value = state.detail.name || state.detail.id || "";
    $("#license-expires").value = "";
    $("#license-enabled").checked = true;
    $("#license-form-error").hidden = true;
  }

  async function deleteLicense(record) {
    const code = record.device_code || "";
    if (!code) return;
    if (!window.confirm(`确认删除设备码 ${code} 的授权？删除后设备下次握手失败，只保留上网功能。`)) return;
    try {
      await api(`/api/licenses/${encodeURIComponent(code)}`, { method: "DELETE" });
      toast("授权已删除", "ok");
      await loadLicenses();
      await refreshAll();
    } catch (error) {
      if (error.status !== 401) toast(`删除授权失败：${error.message}`, "error");
    }
  }

  async function saveLicenseForm(event) {
    event.preventDefault();
    const errorNode = $("#license-form-error");
    errorNode.hidden = true;
    const code = $("#license-code").value.trim();
    if (!code) {
      errorNode.textContent = "请输入设备码 / IMEI";
      errorNode.hidden = false;
      return;
    }
    let expiresAt = null;
    const dateValue = $("#license-expires").value;
    if (dateValue) {
      const date = new Date(`${dateValue}T23:59:59`);
      if (Number.isNaN(date.getTime())) {
        errorNode.textContent = "到期日期无效";
        errorNode.hidden = false;
        return;
      }
      expiresAt = date.toISOString();
    }
    const button = $("#license-save");
    button.disabled = true;
    try {
      await api("/api/licenses", {
        method: "POST",
        body: JSON.stringify({
          device_code: code,
          label: $("#license-label").value.trim(),
          enabled: $("#license-enabled").checked,
          expires_at: expiresAt,
        }),
      });
      toast("授权已保存，等待设备下次握手生效", "ok");
      await loadLicenses();
      await refreshAll();
    } catch (error) {
      errorNode.textContent = error.message;
      errorNode.hidden = false;
      if (error.status !== 401) toast(`保存授权失败：${error.message}`, "error");
    } finally {
      button.disabled = false;
    }
  }

  async function queueCommand(type, args, confirmMessage) {
    if (!state.detail) return false;
    if (!state.detail.online) {
      toast("设备当前离线，无法执行命令", "error");
      return false;
    }
    if (state.detail.authorized === false) {
      toast("设备未授权，仅可使用上网功能", "error");
      return false;
    }
    if (state.queueing) return false;
    if (confirmMessage && !window.confirm(confirmMessage)) return false;
    state.queueing = true;
    try {
      await api(`/api/devices/${encodeURIComponent(state.selectedId)}/commands`, {
        method: "POST",
        body: JSON.stringify({ type, args: args || {} }),
      });
      toast(`命令已排队：${COMMAND_LABELS[type] || type}`, "ok");
      void refreshAll();
      return true;
    } catch (error) {
      if (error.status !== 401) toast(`命令执行失败：${error.message}`, "error");
      return false;
    } finally {
      state.queueing = false;
    }
  }

  async function toggleTakeoverQuick() {
    const device = state.detail;
    if (!device) return;
    const telemetry = telemetryOf(device);
    const auto = telemetry.device_info && telemetry.device_info.auto_takeover;
    if (!auto || typeof auto !== "object") {
      toast("当前设备尚未上报全自动接管状态", "error");
      return;
    }
    const desired = !Boolean(auto.enabled);
    const message = desired
      ? "开启全自动接管？设备会切换到 usbnet=1（4G + 短信），并在已配置 TUN 时启动 Clash；云端管理连接可能短暂受影响。"
      : "关闭全自动接管？不会自动恢复 USB 模式或停止当前运行的 Clash，之后可手动控制。";
    if (!window.confirm(message)) return;
    state.quickPending = { kind: "takeover", desired, at: Date.now() };
    renderQuickControls(device, telemetry);
    const ok = await queueCommand(desired ? "auto_takeover_on" : "auto_takeover_off");
    if (!ok) {
      state.quickPending = null;
      if (state.detail) renderQuickControls(state.detail, telemetryOf(state.detail));
    }
  }

  async function submitProxySubscription(event) {
    event.preventDefault();
    const urlInput = $("#proxy-sub-url");
    const raw = (urlInput && urlInput.value || "").trim();
    if (!raw || raw === "(已保存，不回显)") {
      toast("请填写新的 Clash 订阅 URL", "error");
      return;
    }
    const interval = Math.max(1, Math.min(1440, Number($("#proxy-sub-interval")?.value || 60) || 60));
    const ok = await queueCommand("proxy_subscription", { url: raw, interval_minutes: interval, auto_update: true }, "保存 Clash 订阅？设备端会立即下载订阅内容并替换代理配置，之后按间隔自动更新。");
    if (ok) toast("订阅命令已排队，等待设备端下载", "ok");
  }

  async function refreshProxySubscription() {
    const ok = await queueCommand("proxy_subscription_refresh", undefined, "让设备端立即重新下载订阅并替换 Clash 配置？");
    if (ok) toast("订阅刷新命令已排队", "ok");
  }

  async function clearProxySubscription() {
    const ok = await queueCommand("proxy_subscription_clear", undefined, "清除设备端 Clash 订阅？已下载的 config.yaml 会保留。");
    if (ok) toast("订阅清除命令已排队", "ok");
  }

  async function toggleProxyQuick() {
    const device = state.detail;
    if (!device) return;
    const telemetry = telemetryOf(device);
    const info = telemetry.device_info && typeof telemetry.device_info === "object" ? telemetry.device_info : {};
    const proxy = info.proxy;
    if (!proxy || typeof proxy !== "object") {
      toast("当前设备尚未上报 Clash 代理状态", "error");
      return;
    }
    const desired = !Boolean(proxy.running);
    if (!proxy.supported || !proxy.binary_found || !proxy.config_exists) {
      toast("设备端 Clash 核心或配置尚未就绪", "error");
      return;
    }
    if (info.auto_takeover && info.auto_takeover.enabled && proxy.config_tun) {
      toast("全自动接管正在保持 TUN 代理；请先关闭全自动接管", "error");
      return;
    }
    const message = desired
      ? (proxy.config_tun
        ? "启动设备端 Clash？配置启用 TUN，设备全部流量和云端连接都可能受影响。"
        : "启动设备端 Clash？当前配置未启用 TUN，只开放本地代理端口。")
      : "停止设备端 Clash？依赖代理的流量会回退到默认路由。";
    if (!window.confirm(message)) return;
    state.quickPending = { kind: "proxy", desired, at: Date.now() };
    renderQuickControls(device, telemetry);
    const ok = await queueCommand(desired ? "proxy_on" : "proxy_off");
    if (!ok) {
      state.quickPending = null;
      if (state.detail) renderQuickControls(state.detail, telemetryOf(state.detail));
    }
  }

  function startPolling() {
    stopPolling();
    void refreshAll();
    void loadLicenses();
    state.pollTimer = window.setInterval(() => {
      if (!document.hidden) void refreshAll();
    }, 3000);
    state.licenseTimer = window.setInterval(() => {
      if (!document.hidden) void loadLicenses();
    }, 15000);
  }

  async function boot() {
    try {
      const me = await api("/api/me");
      state.csrf = me.csrf || "";
      state.username = me.username || "";
      showDashboard();
      startPolling();
    } catch (error) {
      if (!$("#login-view").hidden) return;
      showLogin(error.status && error.status !== 401 ? error.message : "");
    }
  }

  $("#login-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const button = $("#login-submit");
    const errorNode = $("#login-error");
    button.disabled = true;
    errorNode.hidden = true;
    try {
      const result = await api("/api/login", {
        method: "POST",
        body: JSON.stringify({
          username: $("#login-user").value,
          password: $("#login-pass").value,
        }),
      });
      state.csrf = result.csrf || "";
      state.username = result.username || "";
      $("#login-pass").value = "";
      showDashboard();
      startPolling();
    } catch (error) {
      errorNode.textContent = error.message || "登录失败";
      errorNode.hidden = false;
    } finally {
      button.disabled = false;
    }
  });

  $("#logout-btn").addEventListener("click", async () => {
    const button = $("#logout-btn");
    button.disabled = true;
    try {
      await api("/api/logout", { method: "POST" });
      state.csrf = "";
      state.username = "";
      state.devices = [];
      state.selectedId = null;
      state.detail = null;
      state.quickPending = null;
      state.licenses = [];
      state.detailSeq += 1;
      showLogin();
    } catch (error) {
      if (error.status !== 401) toast(`退出失败：${error.message}`, "error");
    } finally {
      button.disabled = false;
    }
  });

  $("#refresh-btn").addEventListener("click", () => {
    void refreshAll();
  });

  $("#license-form").addEventListener("submit", (event) => {
    void saveLicenseForm(event);
  });
  $("#license-clear").addEventListener("click", clearLicenseForm);
  $("#license-fill-current").addEventListener("click", fillCurrentDeviceLicense);

  $("#sms-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const phone = $("#sms-phone").value.trim();
    const message = $("#sms-message").value.trim();
    if (!phone || !message) {
      toast("请填写接收号码和短信内容", "error");
      return;
    }
    const button = $("#sms-submit");
    button.disabled = true;
    try {
      const queued = await queueCommand(
        "sms_send",
        { phone, message },
        `确认通过设备发送短信到 ${phone}？`,
      );
      if (queued) $("#sms-message").value = "";
    } finally {
      button.disabled = !state.detail || !state.detail.online || state.detail.authorized === false;
    }
  });

  $("#at-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const command = $("#at-command").value.trim();
    if (!command) {
      toast("请输入 AT 命令", "error");
      return;
    }
    const button = $("#at-submit");
    button.disabled = true;
    try {
      await queueCommand("at", { command }, `确认向模块发送这条 AT 命令？\n${command}`);
    } finally {
      button.disabled = !state.detail || !state.detail.online || state.detail.authorized === false;
    }
  });

  $("#remote-call-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const number = $("#remote-call-number").value.trim();
    if (!number) {
      toast("请输入被叫号码", "error");
      return;
    }
    const button = $("#remote-call-dial");
    button.disabled = true;
    try {
      await queueCommand("call_dial", { number }, `确认拨打 ${number}？`);
    } finally {
      button.disabled = !state.detail || !state.detail.online || state.detail.authorized === false;
    }
  });

  $("#remote-call-answer").addEventListener("click", () => {
    void queueCommand("call_answer", undefined, "确认接听当前来电？");
  });

  $("#remote-call-hangup").addEventListener("click", () => {
    void queueCommand("call_hangup", undefined, "确认挂断当前通话？");
  });

  $("#remote-call-refresh").addEventListener("click", () => {
    void queueCommand("call_status");
  });

  $("#remote-esim-refresh").addEventListener("click", () => {
    void queueCommand("esim_list");
  });

  $("#remote-esim-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const smdp = $("#remote-esim-smdp").value.trim();
    const imei = $("#remote-esim-imei").value.trim();
    if (!smdp || !imei) {
      toast("请填写 SM-DP+ 地址和模块 IMEI", "error");
      return;
    }
    const args = {
      smdp,
      imei,
      matching_id: $("#remote-esim-matching-id").value.trim(),
      confirmation_code: $("#remote-esim-confirmation-code").value.trim(),
      aid: $("#remote-esim-aid").value.trim(),
    };
    const button = $("#remote-esim-download");
    button.disabled = true;
    try {
      await queueCommand(
        "esim_download",
        args,
        "确认下载并添加 eSIM Profile？此操作会修改 eUICC 卡片数据。",
      );
    } finally {
      button.disabled = !state.detail || !state.detail.online || state.detail.authorized === false;
    }
  });

  $("#remote-esim-delete-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    const iccid = $("#remote-esim-delete-iccid").value.trim();
    const aid = $("#remote-esim-delete-aid").value.trim();
    if (!iccid) {
      toast("请填写 Profile ICCID", "error");
      return;
    }
    const args = { iccid };
    if (aid) args.aid = aid;
    const button = $("#remote-esim-delete");
    button.disabled = true;
    try {
      await queueCommand(
        "esim_delete",
        args,
        `确认删除 Profile ${iccid}？此操作通常不可撤销。`,
      );
    } finally {
      button.disabled = !state.detail || !state.detail.online || state.detail.authorized === false;
    }
  });

  $("#takeover-toggle").addEventListener("click", () => {
    void toggleTakeoverQuick();
  });

  $("#proxy-sub-form").addEventListener("submit", (event) => { void submitProxySubscription(event); });
  $("#proxy-sub-refresh").addEventListener("click", () => { void refreshProxySubscription(); });
  $("#proxy-sub-clear").addEventListener("click", () => { void clearProxySubscription(); });
  $("#proxy-toggle").addEventListener("click", () => {
    void toggleProxyQuick();
  });

  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && !$("#dashboard").hidden) void refreshAll();
  });

  window.addEventListener("focus", () => {
    if (!$("#dashboard").hidden) void refreshAll();
  });

  void boot();
})();
