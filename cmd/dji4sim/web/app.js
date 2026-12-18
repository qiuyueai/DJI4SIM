const $ = (selector) => document.querySelector(selector);
let lastSMSCount = null;
let esimHealthPollTimer = null;
let esimHealthInFlight = false;
let networkTrafficTimer = null;
let networkTrafficPrevious = null;
let networkTrafficInFlight = false;
let callPollTimer = null;
let callPollInFlight = false;
let licenseAuthorized = false;
let autoTakeoverEnabled = false;
let autoTakeoverBusy = false;
let autoTakeoverStatus = null;
let proxyStatus = null;
let proxyBusy = false;
let proxySubscription = null;
let proxySubscriptionBusy = false;
let proxyOptions = null;
let proxyOptionsBusy = false;
let deviceInfoTimer = null;
let deviceInfoInFlight = false;
let statusInFlight = false;
let smsInFlight = false;
const licenseLockedElements = new Set();
const licenseAllowedPaths = new Set([
  "/api/health",
  "/api/status",
  "/api/network",
  "/api/network/traffic",
  "/api/network/check-4g",
  "/api/network/check-proxy",
  "/api/license",
]);

function setThemePreference(theme) {
  if (theme === "light" || theme === "dark") {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem("dji4sim-theme", theme);
  } else {
    delete document.documentElement.dataset.theme;
    localStorage.removeItem("dji4sim-theme");
  }
  document.querySelectorAll("[data-theme-option]").forEach((button) => {
    button.setAttribute("aria-pressed", String(button.dataset.themeOption === theme));
  });
}

const savedTheme = localStorage.getItem("dji4sim-theme");
setThemePreference(savedTheme === "light" || savedTheme === "dark" ? savedTheme : "auto");
document.querySelectorAll("[data-theme-option]").forEach((button) => {
  button.addEventListener("click", () => setThemePreference(button.dataset.themeOption));
});

const operatorNames = new Map([
  ["CHN-UNICOM", "中国联通"],
  ["CHINA UNICOM", "中国联通"],
  ["UNICOM", "中国联通"],
  ["46001", "中国联通"],
  ["46006", "中国联通"],
  ["46009", "中国联通"],
  ["CHINA MOBILE", "中国移动"],
  ["CMCC", "中国移动"],
  ["CHN-CMCC", "中国移动"],
  ["46000", "中国移动"],
  ["46002", "中国移动"],
  ["46004", "中国移动"],
  ["46007", "中国移动"],
  ["46008", "中国移动"],
  ["CHINA TELECOM", "中国电信"],
  ["CHN-CT", "中国电信"],
  ["CTCC", "中国电信"],
  ["46003", "中国电信"],
  ["46005", "中国电信"],
  ["46011", "中国电信"],
  ["CBN", "中国广电"],
  ["CHN-CBN", "中国广电"],
  ["CHINA BROADNET", "中国广电"],
  ["46015", "中国广电"],
]);

async function api(path, options = {}) {
  if (!licenseAllows(path)) {
    throw new Error("设备未授权，仅可使用上网功能");
  }
  const response = await fetch(path, {
    ...options,
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error || `HTTP ${response.status}`);
  return data;
}

async function apiForm(path, formData) {
  if (!licenseAllows(path)) {
    throw new Error("设备未授权，仅可使用上网功能");
  }
  const response = await fetch(path, { method: "POST", body: formData });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error || `HTTP ${response.status}`);
  return data;
}

function notice(message, tone = "info") {
  const el = $("#notice");
  el.textContent = message;
  el.dataset.tone = tone;
  el.classList.add("show");
  clearTimeout(notice.timer);
  notice.timer = setTimeout(() => el.classList.remove("show"), 2600);
}

function licenseAllows(path) {
  if (licenseAuthorized) return true;
  const pathname = String(path || "").split("?")[0];
  return licenseAllowedPaths.has(pathname);
}

function applyLicenseUi() {
  if (licenseAuthorized) {
    for (const element of licenseLockedElements) {
      if (element && element.isConnected) element.disabled = false;
    }
    licenseLockedElements.clear();
    syncManualNetworkLocks();
    renderProxyControls();
    renderProxySubscription(proxySubscription);
    renderProxyOptions(proxyOptions);
    if (autoTakeoverStatus) renderAutoTakeover(autoTakeoverStatus);
    return;
  }
  for (const tab of document.querySelectorAll(".tab")) {
    if (tab.dataset.view !== "network" && !tab.disabled) {
      tab.disabled = true;
      licenseLockedElements.add(tab);
    }
  }
  const activeView = document.querySelector(".view.active");
  if (activeView && activeView.id !== "network") {
    const networkTab = document.querySelector('.tab[data-view="network"]');
    if (networkTab) networkTab.click();
  }
  const selectors = [
    "#workmode-sms",
    "#workmode-auto",
    "#usbnet-mode-0",
    "#usbnet-mode-1",
    "#usbnet-mode-2",
    "#usbnet-mode-3",
    "#reboot-module",
    "#sms button, #sms input, #sms select, #sms textarea",
    "#calls button, #calls input, #calls select, #calls textarea",
    "#esim button, #esim input, #esim select, #esim textarea",
    "#device button, #device input, #device select, #device textarea",
    "#at button, #at input, #at select, #at textarea",
  ];
  for (const selector of selectors) {
    for (const element of document.querySelectorAll(selector)) {
      if (!element.disabled) {
        element.disabled = true;
        licenseLockedElements.add(element);
      }
    }
  }
  syncManualNetworkLocks();
  setDeviceInfoPolling(false);
  renderProxyControls();
  renderProxySubscription(proxySubscription);
  renderProxyOptions(proxyOptions);
  if (autoTakeoverStatus) renderAutoTakeover(autoTakeoverStatus);
}

async function loadLicense() {
  const banner = $("#license-banner");
  const text = $("#license-banner-text");
  const wasAuthorized = licenseAuthorized;
  try {
    const status = await api("/api/license");
    licenseAuthorized = Boolean(status.authorized);
    if (licenseAuthorized) {
      banner.hidden = true;
      applyLicenseUi();
      setCallPolling(true);
      if (!wasAuthorized) void loadSMS();
      return;
    }
    const reason = status.reason ? `（${status.reason}）` : "";
    const code = status.device_code ? ` 设备码：${status.device_code}` : "";
    banner.hidden = false;
    text.textContent = `仅可使用上网功能。请登录云管理后台的“授权管理”，将本机 IMEI/设备码加入授权列表。${code}${reason}`;
  } catch (error) {
    licenseAuthorized = false;
    banner.hidden = false;
    text.textContent = `仅可使用上网功能。无法读取授权状态：${error.message}`;
  }
  setCallPolling(false);
  applyLicenseUi();
}

const CALL_STATE_LABELS = {
  idle: "空闲",
  ringing: "有来电",
  active: "通话中",
  dialing: "正在拨打",
  held: "通话保持",
  incoming: "来电",
  waiting: "等待接听",
  alerting: "等待接听",
  unknown: "状态未知",
};
const CALL_DIRECTION_LABELS = { outgoing: "呼出", incoming: "来电", unknown: "方向未知" };
const CALL_MODE_LABELS = { voice: "语音", data: "数据", fax: "传真", unknown: "类型未知" };

function callStatusText(data) {
  if (!data.available) {
    return `通话功能不可用：${data.error || "未知错误"}`;
  }
  const calls = Array.isArray(data.calls) ? data.calls : [];
  if (data.state === "ringing") {
    const numbers = calls
      .filter((call) => call.state === "incoming" || call.state === "waiting")
      .map((call) => call.number)
      .filter(Boolean);
    return numbers.length ? `来电：${numbers.join(" / ")}` : "有来电";
  }
  if (data.state === "active") {
    const numbers = calls.filter((call) => call.state === "active").map((call) => call.number).filter(Boolean);
    return numbers.length ? `通话中：${numbers.join(" / ")}` : "通话中";
  }
  if (data.state === "dialing") return "正在拨打...";
  if (data.state === "held") return "通话已保持";
  if (data.state === "idle") return "空闲";
  return CALL_STATE_LABELS[data.state] || "状态未知";
}

function updateCallBanner(data) {
  const banner = $("#call-banner");
  if (!data.available) {
    banner.hidden = true;
    return;
  }
  const calls = Array.isArray(data.calls) ? data.calls : [];
  const ringing = data.state === "ringing" ||
    calls.some((call) => call.state === "incoming" || call.state === "waiting");
  const hasCalls = calls.length > 0 || ["ringing", "active", "dialing", "held"].includes(data.state);
  if (!ringing && !hasCalls) {
    banner.hidden = true;
    return;
  }
  const title = $("#call-banner-title");
  if (ringing) title.textContent = "来电";
  else if (data.state === "active") title.textContent = "通话中";
  else if (data.state === "dialing") title.textContent = "正在拨号";
  else if (data.state === "held") title.textContent = "通话保持";
  else title.textContent = "通话";
  const numbers = calls
    .map((call) => call.number)
    .filter(Boolean);
  $("#call-banner-text").textContent = numbers.length ? numbers.join(" / ") : "号码未提供";
  const answer = $("#call-banner-answer");
  answer.hidden = !ringing;
  answer.disabled = !ringing;
  $("#call-banner-hangup").disabled = !hasCalls;
  banner.hidden = false;
}

function renderCallList(data) {
  const list = $("#call-list");
  if (!data.available) {
    list.className = "list empty";
    list.textContent = "无法读取通话状态";
    return;
  }
  const calls = Array.isArray(data.calls) ? data.calls : [];
  if (!calls.length) {
    list.className = "list empty";
    list.textContent = "当前无通话";
    return;
  }
  list.className = "list";
  list.replaceChildren();
  for (const call of calls) {
    const item = document.createElement("div");
    item.className = "call-item";
    const number = document.createElement("strong");
    number.className = "call-item-number";
    number.textContent = call.number || "号码未提供";
    const meta = document.createElement("span");
    meta.className = "call-item-meta";
    meta.textContent = [
      CALL_DIRECTION_LABELS[call.direction] || "方向未知",
      CALL_STATE_LABELS[call.state] || "状态未知",
      CALL_MODE_LABELS[call.mode] || "类型未知",
      call.multiparty ? "多方通话" : "",
    ].filter(Boolean).join(" · ");
    item.append(number, meta);
    list.append(item);
  }
}

function updateCallUi(data) {
  $("#call-status").textContent = callStatusText(data);
  renderCallList(data);
  const calls = Array.isArray(data.calls) ? data.calls : [];
  const ringing = data.state === "ringing" ||
    calls.some((call) => call.state === "incoming" || call.state === "waiting");
  const hasCalls = calls.length > 0 || ["ringing", "active", "dialing", "held"].includes(data.state);
  $("#call-answer").disabled = !(licenseAuthorized && data.available && ringing);
  $("#call-hangup").disabled = !(licenseAuthorized && data.available && hasCalls);
  $("#call-dial").disabled = !(licenseAuthorized && data.available);
  updateCallBanner(data);
}

async function loadCalls() {
  if (!licenseAuthorized || callPollInFlight) return;
  callPollInFlight = true;
  try {
    updateCallUi(await api("/api/calls"));
  } catch (error) {
    updateCallUi({ available: false, state: "unknown", calls: [], error: error.message });
  } finally {
    callPollInFlight = false;
  }
}

function setCallPolling(enabled) {
  if (!enabled || !licenseAuthorized) {
    if (callPollTimer) {
      window.clearInterval(callPollTimer);
      callPollTimer = null;
    }
    const banner = $("#call-banner");
    if (banner) banner.hidden = true;
    return;
  }
  if (!callPollTimer) {
    callPollTimer = window.setInterval(() => {
      if (!document.hidden && licenseAuthorized) void loadCalls();
    }, 4000);
  }
  void loadCalls();
}

async function dialCall(event) {
  event.preventDefault();
  const number = $("#call-number").value.trim();
  if (!number) {
    notice("请输入手机号码");
    return;
  }
  const button = $("#call-dial");
  button.disabled = true;
  $("#call-status").textContent = `正在拨打 ${number}...`;
  try {
    await api("/api/calls/dial", { method: "POST", body: JSON.stringify({ number }) });
    notice(`正在拨打 ${number}`);
  } catch (error) {
    notice(error.message);
    $("#call-status").textContent = `拨打失败：${error.message}`;
  } finally {
    await loadCalls();
  }
}

async function answerCall() {
  if (!licenseAuthorized) return;
  try {
    await api("/api/calls/answer", { method: "POST" });
    notice("已接听");
  } catch (error) {
    notice(error.message);
  } finally {
    await loadCalls();
  }
}

async function hangupCall() {
  if (!licenseAuthorized) return;
  try {
    await api("/api/calls/hangup", { method: "POST" });
    notice("已挂断");
  } catch (error) {
    notice(error.message);
  } finally {
    await loadCalls();
  }
}

let modalResolve = null;

function closeModal(result = null) {
  const modal = $("#app-modal");
  modal.hidden = true;
  document.body.classList.remove("modal-open");
  if (modalResolve) {
    const resolve = modalResolve;
    modalResolve = null;
    resolve(result);
  }
}

function showModal({ title, message = "", fields = [], confirmLabel = "确定", danger = false }) {
  if (modalResolve) closeModal(null);
  const modal = $("#app-modal");
  const messageElement = $("#modal-message");
  const fieldsElement = $("#modal-fields");
  const confirmButton = $("#modal-confirm");
  $("#modal-title").textContent = title;
  messageElement.textContent = message;
  messageElement.hidden = !message;
  fieldsElement.replaceChildren(...fields.map((field) => {
    const label = document.createElement("label");
    label.className = "modal-field";
    const caption = document.createElement("span");
    caption.textContent = field.label;
    const input = document.createElement("input");
    input.name = field.name;
    input.type = field.type || "text";
    input.value = field.value || "";
    input.placeholder = field.placeholder || "";
    input.autocomplete = "off";
    if (field.required) input.required = true;
    label.append(caption, input);
    return label;
  }));
  confirmButton.textContent = confirmLabel;
  confirmButton.className = danger ? "danger modal-danger" : "";
  modal.hidden = false;
  document.body.classList.add("modal-open");
  const firstInput = fieldsElement.querySelector("input");
  setTimeout(() => (firstInput || confirmButton).focus(), 0);
  return new Promise((resolve) => { modalResolve = resolve; });
}

$("#modal-form").addEventListener("submit", (event) => {
  event.preventDefault();
  const values = {};
  event.currentTarget.querySelectorAll(".modal-fields input").forEach((input) => {
    values[input.name] = input.value.trim();
  });
  closeModal(values);
});
$("#modal-cancel").addEventListener("click", () => closeModal(null));
$("#modal-close").addEventListener("click", () => closeModal(null));
$("#app-modal").addEventListener("click", (event) => {
  if (event.target === event.currentTarget) closeModal(null);
});
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && !$("#app-modal").hidden) closeModal(null);
});

async function copySMSCode(code) {
  try {
    await navigator.clipboard.writeText(code);
    notice(`验证码 ${code} 已复制`);
  } catch (error) {
    notice("复制失败，请手动复制验证码");
  }
}

function renderHardwareDetails(status) {
  const panel = $("#hardware-details");
  const device = status.usb_device;
  if (!device && !status.discovery_error) {
    panel.hidden = true;
    panel.replaceChildren();
    return;
  }

  const title = document.createElement("strong");
  title.textContent = device ? "已检测到大疆 USB 设备" : "未检测到可用硬件";

  const detail = document.createElement("p");
  if (device) {
    const interfaceText = Array.isArray(device.interfaces)
      ? `${device.interfaces.length} 个 USB interface`
      : "interface 未知";
    detail.textContent = [
      `${device.vendor || "DJI"} ${device.product || ""}`.trim(),
      `${device.vendor_id}:${device.product_id}`,
      device.mode,
      interfaceText,
    ].filter(Boolean).join(" · ");
  } else {
    detail.textContent = status.discovery_error || "设备未枚举";
  }

  const hint = document.createElement("small");
  hint.textContent = status.discovery_error
    ? `当前限制：${status.discovery_error}`
    : "AT 串口可用后，短信和 eSIM/卡片操作会自动启用。";

  panel.hidden = false;
  panel.replaceChildren(title, detail, hint);
}

function setValue(id, text, tone = "") {
  const el = $(id);
  el.textContent = text || "--";
  el.className = tone;
}

function displayOperatorName(value) {
  const raw = String(value || "").trim();
  if (!raw) return "--";
  return operatorNames.get(raw.toUpperCase()) || raw;
}

function displayWorkMode(value) {
	if (value === null || value === undefined || value === "") {
	  return { label: "待读取", tone: "muted" };
	}
  switch (Number(value)) {
    case 0: return { label: "短信模式", tone: "info" };
    case 1: return { label: "自动模式", tone: "info" };
    case 2: return { label: "实验模式 2", tone: "warn" };
    case 3: return { label: "实验模式 3", tone: "warn" };
    default: return { label: "待读取", tone: "muted" };
  }
}

function signalTone(dbm) {
  const value = Number(dbm);
  if (!Number.isFinite(value) || value === 0) return "muted";
  if (value >= -65) return "good";
  if (value >= -75) return "signal-fair";
  if (value >= -85) return "warn";
  if (value >= -95) return "orange";
  return "bad";
}

async function loadStatus() {
  if (statusInFlight) return;
  statusInFlight = true;
  try {
    const status = await api("/api/status");
    setValue("#operator", displayOperatorName(status.operator), status.operator ? "info" : "muted");
    setValue("#signal", status.signal_dbm ? `${status.signal_dbm} dBm` : "--", signalTone(status.signal_dbm));
    setValue("#network-mode", status.network_mode || status.reg_status_text || "--", status.network_mode ? "info" : "muted");
    setValue(
      "#sim",
      status.sim_inserted ? "已插入" : (status.usb_device ? "待读取" : "未检测到"),
      status.sim_inserted ? "good" : (status.usb_device ? "warn" : "bad"),
    );
    setValue("#phone-number", status.phone_number || "--", status.phone_number ? "info" : "muted");
    const workMode = Object.prototype.hasOwnProperty.call(status, "usbnet_mode")
      ? displayWorkMode(status.usbnet_mode)
      : displayWorkMode(null);
    setValue("#work-mode", workMode.label, workMode.tone);
    $("#device-summary").textContent =
      status.hardware_status || [status.imei, status.firmware].filter(Boolean).join(" · ") || "模块初始化中";
    renderHardwareDetails(status);
  } catch (error) {
    $("#device-summary").textContent = error.message;
  } finally {
    statusInFlight = false;
  }
}

async function loadSMS() {
  if (smsInFlight) return;
  smsInFlight = true;
  const list = $("#sms-list");
  if (!licenseAuthorized) {
    list.className = "list empty";
    list.textContent = "设备未授权";
    $("#sms-status").textContent = "仅可使用上网功能";
    smsInFlight = false;
    return;
  }
  try {
    const [messages, status] = await Promise.all([
      api("/api/sms"),
      api("/api/sms/status"),
    ]);
    const pollText = status.polling
      ? `自动轮询 ${status.poll_interval_s || 8}s`
      : (status.urc_receiving ? "URC 自动接收已开启" : "自动轮询未启用");
    const cleanupText = status.auto_cleanup_me ? "自动清理 ME 已开启" : "自动清理 ME 未开启";
    const errorText = status.last_poll_error ? ` · 最近错误：${status.last_poll_error}` : "";
    $("#sms-status").textContent = `当前缓存 ${messages.length} 条短信 · ${pollText} · ${cleanupText}${errorText}`;
    if (lastSMSCount !== null && messages.length > lastSMSCount) {
      notice(`收到 ${messages.length - lastSMSCount} 条新短信`);
    }
    lastSMSCount = messages.length;
    if (!messages.length) {
      list.className = "list empty";
      list.textContent = "暂无短信";
      return;
    }
    list.className = "list";
    list.replaceChildren(...messages.map((message) => {
      const row = document.createElement("article");
      row.className = "item";
      const sender = document.createElement("strong");
      sender.textContent = message.sender || "未知号码";
      const content = document.createElement("p");
      content.textContent = message.content;
      const time = document.createElement("time");
      time.textContent = new Date(message.timestamp).toLocaleString();
      if (message.code) {
        const actions = document.createElement("div");
        actions.className = "sms-actions";
        const badge = document.createElement("span");
        badge.className = "code-badge";
        badge.textContent = `验证码 ${message.code}`;
        const copy = document.createElement("button");
        copy.className = "secondary compact";
        copy.type = "button";
        copy.textContent = "复制";
        copy.addEventListener("click", () => copySMSCode(message.code));
        actions.append(badge, copy, time);
        row.append(sender, content, actions);
      } else {
        row.append(sender, content, time);
      }
      return row;
    }));
  } catch (error) {
    $("#sms-status").textContent = `读取列表失败：${error.message}`;
    notice(error.message, "error");
  } finally {
    smsInFlight = false;
  }
}

function profileRows(value) {
  const groups = Array.isArray(value) ? value : value?.profiles || [];
  return groups.flatMap((group) =>
    (group.profiles || []).map((profile) => ({ ...profile, aid: group.aid_hex || "" })),
  );
}

function profileDisplayName(profile) {
  return profile?.name || profile?.service_provider_name || profile?.iccid || "未命名 Profile";
}

function activeProfile(profiles) {
  return profiles.find((profile) => profile.state === 1) || null;
}

function maskIdentifier(value, keep = 4) {
  const text = String(value || "");
  if (text.length <= keep * 2) return text;
  return `${text.slice(0, keep)} ${"•".repeat(Math.max(4, text.length - keep * 2))} ${text.slice(-keep)}`;
}

function maskPhoneNumber(value) {
  const text = String(value || "").trim();
  const digitCount = [...text].filter((char) => /\d/.test(char)).length;
  if (digitCount <= 8) return text;
  let digitIndex = 0;
  return [...text].map((char) => {
    if (!/\d/.test(char)) return char;
    digitIndex += 1;
    return digitIndex > 4 && digitIndex <= digitCount - 4 ? "*" : char;
  }).join("");
}

async function copyIdentifier(value, label) {
  try {
    await navigator.clipboard.writeText(value);
    notice(`${label} 已复制`);
  } catch (error) {
    notice(`复制 ${label} 失败，请手动复制`);
  }
}

async function editProfileNote(profile, note) {
  const values = await showModal({
    title: "编辑模块资料",
    message: "这些资料保存在大疆模块中，并按 ICCID 与当前 Profile 关联。",
    confirmLabel: "保存",
    fields: [
      { name: "label", label: "模块内名称", value: note.label || "", placeholder: "可选" },
      { name: "phone", label: "模块号码", value: note.phone || "", placeholder: "可选" },
      { name: "tags", label: "用途标签", value: note.tags || "", placeholder: "例如：英国验证码" },
    ],
  });
  if (!values) return;
  try {
    await api("/api/esim/module-notes", {
      method: "PUT",
      body: JSON.stringify({ iccid: profile.iccid, label: values.label, phone: values.phone, tags: values.tags }),
    });
    notice("模块资料已保存");
    await loadESIM();
  } catch (error) {
    notice(error.message);
  }
}

function phonebookCheck(label, ok, detail) {
  const card = document.createElement("div");
  card.className = `phonebook-check ${ok ? "ok" : ""}`;
  const title = document.createElement("strong");
  title.textContent = label;
  const text = document.createElement("small");
  text.textContent = detail;
  card.append(title, text);
  return card;
}

async function probeESIMPhonebook() {
  const button = $("#probe-esim-phonebook");
  const status = $("#esim-phonebook-status");
  const resultPanel = $("#esim-phonebook-result");
  button.disabled = true;
  status.textContent = "正在检测卡内通讯录能力，不会写入联系人...";
  resultPanel.hidden = true;
  try {
    const result = await api("/api/esim/phonebook/probe", { method: "POST" });
    const supported = result.storage_supported && result.storage_selected;
    const portable = supported && result.read_supported && result.write_supported;
    status.textContent = portable
      ? "已确认当前 Profile 支持卡内通讯录读写；尚未写入任何联系人。"
      : "当前 Profile 未完整确认卡内通讯录读写能力；不会进行写入。";
    resultPanel.replaceChildren(
      phonebookCheck("SIM 通讯录", result.storage_supported, result.storage_supported ? "支持 SM 卡内存储" : "未发现 SM 卡内存储"),
      phonebookCheck("当前卡片", result.storage_selected, result.storage_selected ? "已安全选中 SM 存储" : "无法选中 SM 存储"),
      phonebookCheck("读取能力", result.read_supported, result.read_supported ? "模块支持读取卡内联系人" : "模块未确认读取命令"),
      phonebookCheck("写入接口", result.write_supported, result.write_supported ? "模块声明支持写入接口" : "模块未确认写入命令"),
      phonebookCheck("当前状态", supported, result.storage_status || "未返回容量信息"),
    );
    resultPanel.hidden = false;
  } catch (error) {
    status.textContent = `通讯录检测失败：${error.message}`;
  } finally {
    button.disabled = false;
  }
}

function esimEIDRows(value) {
  const eids = value?.chip_info?.eids;
  return Array.isArray(eids) ? eids : [];
}

function renderESIMChip(overview) {
  const panel = $("#esim-chip");
  const chip = overview?.chip_info || {};
  const eids = esimEIDRows(overview);
  if (!chip.sku_name && !chip.serial_number && !chip.firmware && !eids.length) {
    panel.hidden = true;
    panel.replaceChildren();
    return;
  }
  panel.hidden = false;
  panel.replaceChildren(
    diagnosticCard("卡类型", chip.sku_name || "eUICC/eSIM 卡片"),
    diagnosticCard("固件", chip.firmware || "--", chip.serial_number ? `序列号 ${chip.serial_number}` : ""),
    diagnosticCard("EID", eids.map((item) => item.eid).filter(Boolean).join(" · ") || "--"),
  );
}

function renderESIMEIDList(overview) {
  const eids = esimEIDRows(overview);
  if (!eids.length) return [];
  return eids.map((item) => {
    const row = document.createElement("article");
    row.className = "item esim-info-row";
    const name = document.createElement("strong");
    name.textContent = "已识别 eUICC";
    const detail = document.createElement("p");
    detail.textContent = [
      item.eid ? `EID ${item.eid}` : "",
      item.aid ? `AID ${item.aid}` : "",
      item.free_nvram ? `可用空间 ${item.free_nvram}` : "",
      item.firmware ? `固件 ${item.firmware}` : "",
    ].filter(Boolean).join("\n");
    const status = document.createElement("small");
    status.textContent = item.spec || item.spec_guess || "eSIM";
    row.append(name, detail, status);
    return row;
  });
}

function renderESIMEIDPanel(rows) {
  if (!rows.length) return null;
  const panel = document.createElement("details");
  panel.className = "esim-euicc-panel";
  const heading = document.createElement("summary");
  heading.className = "esim-euicc-heading";
  const title = document.createElement("strong");
  title.textContent = "已识别 eUICC";
  const hint = document.createElement("small");
  hint.textContent = rows.length > 1 ? `${rows.length} 张 eSIM 卡片` : "卡片信息";
  heading.append(title, hint);
  panel.append(heading, ...rows);
  return panel;
}

async function loadESIMHealth() {
  if (esimHealthInFlight) return;
  esimHealthInFlight = true;
  const section = $("#esim-runtime-section");
  const panel = $("#esim-runtime");
  section.hidden = false;
  panel.replaceChildren(diagnosticCard("Profile 检查", "正在检测"));
  try {
    const health = await api("/api/esim/health");
    if (health.card_type === "physical_sim") {
      section.hidden = true;
      return;
    }
    if (!health.active_profile) {
      panel.replaceChildren(diagnosticCard("Profile 检查", health.message || "未发现已启用 Profile"));
      return;
    }
    const profile = health.active_profile;
    const signal = Number.isFinite(health.signal_dbm) ? `${health.signal_dbm} dBm` : "--";
    panel.replaceChildren(
      diagnosticCard("当前启用", profileDisplayName(profile), profile.iccid ? `ICCID ${maskIdentifier(profile.iccid)}` : ""),
      diagnosticCard("模块实际卡", health.module_iccid ? maskIdentifier(health.module_iccid) : "--", health.imsi ? `IMSI ${health.imsi}` : ""),
      diagnosticCard("蜂窝注册", health.registration || "未注册", [displayOperatorName(health.operator), health.network_mode].filter(Boolean).join(" · ")),
      diagnosticCard("信号", signal, health.registered ? "模块已接管当前 Profile" : "等待网络注册"),
    );
  } catch (error) {
    panel.replaceChildren(diagnosticCard("Profile 检查", "暂时无法读取", error.message));
  } finally {
    esimHealthInFlight = false;
  }
}

function setESIMHealthPolling(enabled) {
  clearInterval(esimHealthPollTimer);
  esimHealthPollTimer = null;
  if (!enabled) return;
  esimHealthPollTimer = setInterval(() => {
    if ($("#esim").classList.contains("active")) void loadESIMHealth();
  }, 30000);
}

function diagnosticCard(label, value, detail = "") {
  const card = document.createElement("div");
  card.className = "diagnostic-card";
  const span = document.createElement("span");
  span.textContent = label;
  const strong = document.createElement("strong");
  strong.textContent = value || "--";
  card.append(span, strong);
  if (detail) {
    const small = document.createElement("small");
    small.textContent = detail;
    card.append(small);
  }
  return card;
}

function renderNetworkCheck(label, result) {
  const list = $("#network-checks");
  list.className = "list";
  const row = document.createElement("article");
  row.className = `item check-item ${result.ok ? "ok" : "bad"}`;
  const name = document.createElement("strong");
  name.textContent = label;
  const detail = document.createElement("p");
  detail.textContent = result.detail || result.summary || "";
  const status = document.createElement("small");
  status.textContent = result.ok ? "通过" : "未通过";
  row.append(name, detail, status);
  const existing = [...list.querySelectorAll(".item")].filter((item) => item.dataset.label !== label);
  row.dataset.label = label;
  list.replaceChildren(row, ...existing);
}

async function runNetworkCheck(label, path, button) {
  button.disabled = true;
  try {
    const result = await api(path, { method: "POST" });
    renderNetworkCheck(label, result);
    notice(result.summary || "检测完成");
  } catch (error) {
    renderNetworkCheck(label, { ok: false, summary: "检测失败", detail: error.message });
    notice(error.message);
  } finally {
    button.disabled = false;
  }
}

async function loadNetwork() {
  const grid = $("#network-grid");
  const ifaceList = $("#network-interfaces");
  $("#network-status").textContent = "正在读取网络诊断...";
  try {
    const diag = await api("/api/network");
    const active = Array.isArray(diag.active_contexts) ? diag.active_contexts.join(", ") : "";
    const apns = Array.isArray(diag.pdp_contexts)
      ? diag.pdp_contexts.map((ctx) => `${ctx.id}:${ctx.apn}`).join(" · ")
      : "";
    const addresses = Array.isArray(diag.pdp_addresses) ? diag.pdp_addresses.join(" · ") : "";
    const usb = diag.usb_device
      ? `${diag.usb_device.vendor || ""} ${diag.usb_device.product || ""} (${diag.usb_device.vendor_id}:${diag.usb_device.product_id})`
      : "未检测到";
    const route = diag.default_route || {};
    const routeText = route.interface
      ? `${route.interface}${route.gateway ? ` -> ${route.gateway}` : ""}`
      : "未知";
    grid.replaceChildren(
      diagnosticCard("USB 网卡", diag.usb_network_present ? "已识别" : "未识别", "本机是否出现可用 USB 网络接口"),
      diagnosticCard("默认出口", routeText, "当前本机实际优先使用的网卡和网关"),
      diagnosticCard("usbnet", diag.usbnet_mode || "未知", "模块当前 USB 网络模式"),
      diagnosticCard("蜂窝数据", active ? `已激活 ${active}` : "未激活", "PDP context 激活状态"),
      diagnosticCard("蜂窝 IP", addresses || "无", "模块侧拿到的数据网络地址"),
      diagnosticCard("APN", apns || "无", "当前可见 PDP 配置"),
      diagnosticCard("USB 枚举", usb, diag.usb_device?.mode || ""),
    );

    const errorText = diag.errors ? ` · 错误：${Object.values(diag.errors).join("；")}` : "";
    $("#network-status").textContent = diag.usb_network_present
      ? `本机已识别 USB 网络接口${errorText}`
      : `蜂窝侧可能已通，但本机尚未识别 USB 网卡${errorText}`;

    const interfaces = Array.isArray(diag.mac_interfaces) ? diag.mac_interfaces : [];
    if (!interfaces.length) {
      ifaceList.className = "list empty";
      ifaceList.textContent = "未读取到网络接口";
      return;
    }
    ifaceList.className = "list";
    ifaceList.replaceChildren(...interfaces.map((item) => {
      const row = document.createElement("article");
      row.className = "item";
      const name = document.createElement("strong");
      name.textContent = item.name;
      const detail = document.createElement("p");
      detail.textContent = [item.kind, item.status, item.ipv4].filter(Boolean).join(" · ");
      const status = document.createElement("small");
      status.textContent = item.status === "active" ? "active" : "inactive";
      row.append(name, detail, status);
      return row;
    }));
  } catch (error) {
    $("#network-status").textContent = `读取网络诊断失败：${error.message}`;
    grid.replaceChildren();
    ifaceList.className = "list empty";
    ifaceList.textContent = "读取失败";
    notice(error.message);
  }
}

function formatUptime(seconds) {
  let value = Math.max(0, Math.floor(Number(seconds || 0)));
  const days = Math.floor(value / 86400);
  value %= 86400;
  const hours = Math.floor(value / 3600);
  value %= 3600;
  const minutes = Math.floor(value / 60);
  const parts = [];
  if (days) parts.push(`${days} 天`);
  if (hours) parts.push(`${hours} 小时`);
  if (minutes) parts.push(`${minutes} 分钟`);
  if (!parts.length) parts.push(`${value % 60} 秒`);
  return parts.join(" ");
}

function renderHostInfo(host) {
  $("#host-info-grid").replaceChildren(
    diagnosticCard("主机名", host.hostname || "--", "运行 DJI4SIM 的主机"),
    diagnosticCard("操作系统", `${host.os || "--"} / ${host.arch || "--"}`, `Go ${host.go_version || "--"}`),
    diagnosticCard("CPU 逻辑核心", host.cpu_count ? String(host.cpu_count) : "--", "runtime.NumCPU()"),
    diagnosticCard("进程 PID", host.pid ? String(host.pid) : "--", `已运行 ${formatUptime(host.uptime_seconds)}`),
    diagnosticCard("本机界面", host.local_ui || "--", "仅建议通过环回地址访问"),
  );
}

function renderModuleInfo(status) {
  const simState = status.sim_inserted ? "SIM 已插入" : "SIM 未就绪";
  $("#module-info-grid").replaceChildren(
    diagnosticCard("IMEI", status.imei || "--"),
    diagnosticCard("固件", status.firmware || "--"),
    diagnosticCard("ICCID", status.iccid || "--"),
    diagnosticCard("IMSI", status.imsi || "--"),
    diagnosticCard("运营商", displayOperatorName(status.operator) || "--"),
    diagnosticCard("本机号码", status.phone_number || "--"),
    diagnosticCard("网络", status.network_mode || "--"),
    diagnosticCard("信号", status.signal_dbm ? `${status.signal_dbm} dBm` : "--"),
    diagnosticCard("注册状态", status.reg_status_text || "--", simState),
    diagnosticCard("APN", status.apn || "--"),
    diagnosticCard("USB 工作模式", status.usbnet_mode !== undefined ? String(status.usbnet_mode) : "--"),
  );
}

function renderHostInterfaces(interfaces) {
  const list = $("#host-interfaces");
  if (!Array.isArray(interfaces) || interfaces.length === 0) {
    list.className = "list empty";
    list.textContent = "未读取到主机网络接口";
    return;
  }
  list.className = "list";
  list.replaceChildren(...interfaces.map((item) => {
    const row = document.createElement("article");
    row.className = "item";
    const name = document.createElement("strong");
    name.textContent = item.name || "--";
    const detail = document.createElement("p");
    detail.textContent = [
      item.mac,
      ...(Array.isArray(item.addresses) ? item.addresses : []),
      ...(Array.isArray(item.flags) ? item.flags : []),
    ].filter(Boolean).join(" · ");
    row.append(name, detail);
    return row;
  }));
}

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

function setSwitchState(button, checked, disabled, busy, label) {
  if (!button) return;
  button.setAttribute("aria-checked", String(Boolean(checked)));
  button.disabled = Boolean(disabled || busy);
  button.setAttribute("aria-busy", String(Boolean(busy)));
  button.classList.toggle("loading", Boolean(busy));
  if (label) button.setAttribute("aria-label", label);
}

function renderAutoTakeover(status) {
  autoTakeoverStatus = status || null;
  autoTakeoverEnabled = Boolean(status && status.enabled);
  document.body.classList.toggle("auto-takeover-on", autoTakeoverEnabled);
  const toggle = $("#takeover-toggle");
  const label = $("#takeover-state");
  const detail = $("#takeover-detail");
  const steps = $("#takeover-steps");
  if (!toggle) return;
  const phase = status && status.phase ? status.phase : "disabled";
  const phaseLabel = AUTO_TAKEOVER_PHASE_LABELS[phase] || phase;
  setSwitchState(
    toggle,
    autoTakeoverEnabled,
    !status || !licenseAuthorized || autoTakeoverBusy,
    autoTakeoverBusy,
    "全自动接管模式",
  );
  if (label) {
    label.textContent = autoTakeoverBusy ? "切换中…" : phaseLabel;
    const tone = !autoTakeoverEnabled ? "off" : (phase === "ready" ? "on" : "warn");
    label.className = `state-pill ${tone}${autoTakeoverBusy ? " busy" : ""}`;
  }
  if (detail) {
    detail.textContent = status && status.message
      ? status.message
      : "开启后自动切到 4G 自动模式，并保持已配置的 TUN 代理运行。";
    if (status && status.last_error) {
      detail.textContent += ` · ${status.last_error}`;
    }
  }
  if (steps) {
    const items = Array.isArray(status && status.steps) ? status.steps : [];
    steps.hidden = !status || !status.enabled || !items.length;
    steps.replaceChildren(...items.map((item) => {
      const row = document.createElement("div");
      row.className = `takeover-step ${item.status || "pending"}`;
      const dot = document.createElement("span");
      dot.className = "takeover-step-dot";
      dot.setAttribute("aria-hidden", "true");
      const copy = document.createElement("div");
      const name = document.createElement("strong");
      name.textContent = item.label || item.key || "步骤";
      const note = document.createElement("small");
      note.textContent = item.detail || "";
      copy.append(name, note);
      const state = document.createElement("span");
      state.className = "takeover-step-state";
      state.textContent = AUTO_TAKEOVER_STEP_LABELS[item.status] || item.status || "等待";
      row.append(dot, copy, state);
      return row;
    }));
  }
  syncManualNetworkLocks();
  renderProxyControls();
}

function syncManualNetworkLocks() {
  const blocked = autoTakeoverEnabled;
  for (const selector of ["#workmode-sms", "#usbnet-mode-0", "#usbnet-mode-2", "#usbnet-mode-3"]) {
    const button = $(selector);
    if (!button) continue;
    if (blocked) {
      button.disabled = true;
      button.dataset.takeoverBlocked = "true";
      button.title = "全自动接管模式已开启；请先关闭接管模式，再手动切换";
    } else if (button.dataset.takeoverBlocked === "true") {
      delete button.dataset.takeoverBlocked;
      button.disabled = !licenseAuthorized;
      button.removeAttribute("title");
    }
  }
}

function renderProxyControls() {
  const toggle = $("#proxy-toggle");
  if (!toggle) return;
  const label = $("#proxy-state");
  const detail = $("#proxy-toggle-detail");
  const status = proxyStatus;
  let canToggle = Boolean(status && status.supported && status.binary_found && status.config_exists);
  let stateText = status && status.running ? "已开启" : "已关闭";
  let tone = status && status.running ? "on" : "off";
  let note = "使用已上传的 Clash/mihomo 配置；TUN 开启时接管主机流量。";
  if (!status) {
    stateText = "读取中";
    note = "正在读取代理状态…";
  } else if (!status.supported) {
    canToggle = false;
    stateText = "不可用";
    note = "当前平台不支持代理控制。";
  } else if (!status.binary_found) {
    canToggle = false;
    stateText = "核心缺失";
    tone = "warn";
    note = "未找到 mihomo/Clash 核心，请先安装核心并刷新。";
  } else if (!status.config_exists) {
    canToggle = false;
    stateText = "配置缺失";
    tone = "warn";
    note = "尚未上传 Clash YAML 或从订阅获取配置。";
  } else if (autoTakeoverEnabled && status.config_tun) {
    canToggle = false;
    stateText = status.running ? "接管中" : "等待接管";
    tone = status.running ? "on" : "warn";
    note = "全自动接管模式会保持 TUN 代理运行；关闭接管后可手动停止。";
  } else if (status.config_tun) {
    note = "配置已启用 TUN；启动后会接管主机全部流量。";
  } else {
    note = "配置未启用 TUN；仅开放本地代理端口，不会接管全部流量。";
  }
  const running = Boolean(status && status.running);
  setSwitchState(toggle, running, !canToggle || !licenseAuthorized || proxyBusy, proxyBusy, "Clash 源头代理");
  if (label) {
    label.textContent = proxyBusy ? "切换中…" : stateText;
    label.className = `state-pill ${tone}${proxyBusy ? " busy" : ""}`;
  }
  if (detail) {
    detail.textContent = proxyBusy ? "正在发送代理控制请求..." : note;
    if (status && status.last_error) detail.textContent += ` · ${status.last_error}`;
  }
}

function renderProxyStatus(status) {
  proxyStatus = status || null;
  const running = Boolean(status && status.running);
  const configState = status && status.config_exists ? "配置已存在" : "配置不存在";
  const tun = status && status.config_tun ? "TUN 已启用" : "TUN 未启用";
  $("#proxy-status").textContent = status
    ? `Clash ${running ? "运行中" : "已停止"} · ${configState} · ${tun}${status.last_error ? ` · ${status.last_error}` : ""}`
    : "代理管理器不可用";
  const grid = $("#proxy-info-grid");
  if (!status) {
    grid.replaceChildren();
    $("#proxy-log").textContent = "代理管理器不可用";
    renderProxyControls();
    return;
  }
  const subscription = status.subscription || {};
  const subscriptionDetail = subscription.configured
    ? [
        subscription.interval_hours ? `每 ${subscription.interval_hours} 小时` : "",
        subscription.last_success_at ? `上次成功 ${formatLocalDateTime(subscription.last_success_at)}` : "尚未成功更新",
        subscription.last_error ? `错误：${subscription.last_error}` : "",
      ].filter(Boolean).join(" · ")
    : "可在下方填写订阅地址";
  grid.replaceChildren(
    diagnosticCard("核心", status.binary_found ? "已找到" : "未找到", status.binary_path || "请放置 mihomo.exe"),
    diagnosticCard("运行状态", running ? "运行中" : "已停止", status.pid ? `PID ${status.pid}` : ""),
    diagnosticCard("配置", status.config_exists ? "已就绪" : "缺失", status.config_path || "--"),
    diagnosticCard("TUN 模式", status.config_tun ? "启用" : "未启用", "源头级接管依赖配置中的 tun.enable: true"),
    diagnosticCard("订阅更新", subscription.configured ? "已配置" : "未配置", subscriptionDetail),
    diagnosticCard("日志目录", status.directory || "--", status.latest_log || ""),
  );
  const lines = Array.isArray(status.log_tail) ? status.log_tail : [];
  $("#proxy-log").textContent = lines.length ? lines.join("\n") : "尚无代理日志";
  renderProxyControls();
}

function renderWifiStatus(info) {
  const host = (info && info.host) || {};
  const module = (info && info.module) || null;
  const hostText = host.available
    ? `主机 Wi-Fi 可用${host.adapter ? `（${host.adapter}）` : ""}`
    : `主机 Wi-Fi 不可用${host.message ? `（${host.message}）` : ""}`;
  const moduleText = module
    ? `模块 Wi-Fi：${module.supported ? "检测到 QWIFICFG 响应" : "未检测到支持"}`
    : "模块 Wi-Fi：尚未探测";
  $("#wifi-status").textContent = `${hostText} · ${moduleText}`;
  const grid = $("#wifi-info-grid");
  grid.replaceChildren(
    diagnosticCard(
      "主机 Wi-Fi",
      host.available ? "可用" : "不可用",
      [host.adapter, host.service_state ? `WlanSvc ${host.service_state}` : ""].filter(Boolean).join(" · "),
    ),
    diagnosticCard(
      "主机 AP",
      host.ap_running ? "运行中" : "未运行",
      host.message || "",
    ),
    diagnosticCard(
      "模块 Wi-Fi",
      module ? (module.supported ? "命令可用" : "不支持") : "未探测",
      module ? module.message || "" : "点击“探测 Wi-Fi”检查 AT+QWIFICFG",
    ),
    diagnosticCard(
      "模块 AP",
      module && module.ap_capable ? "可能支持" : "当前未确认",
      "仅探测命令能力；实际 AP 启动需对应固件和 WLAN 硬件",
    ),
  );
}

async function loadDeviceInfo(options = {}) {
  const label = $("#device-info-status");
  if (deviceInfoInFlight) return;
  deviceInfoInFlight = true;
  if (!options.quiet) label.textContent = "正在读取设备信息...";
  try {
    const [info, status, takeover] = await Promise.all([
      api("/api/device-info"),
      api("/api/status"),
      api("/api/auto-takeover"),
    ]);
    renderHostInfo(info.host || {});
    renderModuleInfo(status || {});
    renderHostInterfaces(info.host ? info.host.interfaces : []);
    renderProxyStatus(info.proxy || null);
    renderWifiStatus(info.wifi || {});
    renderAutoTakeover(takeover || info.auto_takeover || null);
    label.textContent = `设备信息已更新 · 演示模式 ${info.demo ? "开启" : "关闭"}`;
  } catch (error) {
    label.textContent = `读取设备信息失败：${error.message}`;
    if (!options.quiet) notice(error.message, "error");
  } finally {
    deviceInfoInFlight = false;
  }
}

async function loadProxyStatus() {
  try {
    renderProxyStatus(await api("/api/proxy/status"));
  } catch (error) {
    $("#proxy-status").textContent = `读取代理状态失败：${error.message}`;
    notice(`读取代理状态失败：${error.message}`, "error");
  }
  await loadProxySubscription(false);
  await loadProxyOptions();
}

function formatLocalDateTime(value) {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : date.toLocaleString();
}

function renderProxySubscription(detail) {
  proxySubscription = detail || null;
  const configured = Boolean(proxySubscription && proxySubscription.configured);
  const status = $("#proxy-subscription-status");
  if (status) {
    if (proxySubscriptionBusy) {
      status.textContent = "正在更新 Clash 订阅...";
    } else if (!proxySubscription) {
      status.textContent = "订阅状态不可用";
    } else if (!configured) {
      status.textContent = "尚未配置 Clash 订阅地址";
    } else {
      const parts = [`订阅已配置 · 每 ${proxySubscription.interval_hours || 6} 小时自动更新`];
      if (proxySubscription.last_success_at) {
        parts.push(`上次成功 ${formatLocalDateTime(proxySubscription.last_success_at)}`);
      }
      if (proxySubscription.last_error) {
        parts.push(`上次失败：${proxySubscription.last_error}`);
      }
      status.textContent = parts.join(" · ");
    }
  }
  const locked = proxySubscriptionBusy || !licenseAuthorized;
  const refreshButton = $("#proxy-subscription-refresh");
  const clearButton = $("#proxy-subscription-clear");
  const submitButton = $("#proxy-subscription-submit");
  if (refreshButton) refreshButton.disabled = locked || !configured;
  if (clearButton) clearButton.disabled = locked || !configured;
  if (submitButton) submitButton.disabled = locked;
}

async function loadProxySubscription(fillForm = true) {
  try {
    const detail = await api("/api/proxy/subscription");
    if (fillForm) {
      $("#proxy-subscription-url").value = detail.url || "";
      $("#proxy-subscription-interval").value = detail.interval_hours || 6;
      $("#proxy-subscription-agent").value = detail.user_agent || "";
    }
    renderProxySubscription(detail);
  } catch (error) {
    const status = $("#proxy-subscription-status");
    if (status) status.textContent = `读取订阅状态失败：${error.message}`;
    renderProxySubscription(null);
  }
}

async function refreshProxySubscriptionFromUI() {
  if (proxySubscriptionBusy) return;
  proxySubscriptionBusy = true;
  renderProxySubscription(proxySubscription);
  try {
    const result = await api("/api/proxy/subscription/refresh", { method: "POST" });
    renderProxySubscription(result.subscription || null);
    if (result.status) renderProxyStatus(result.status);
    notice("Clash 订阅已更新", "ok");
    void loadProxyOptions();
    refreshDeviceSoon();
  } catch (error) {
    notice(`订阅更新失败：${error.message}`, "error");
    try {
      renderProxySubscription(await api("/api/proxy/subscription"));
    } catch (_) {}
    await loadProxyStatus();
  } finally {
    proxySubscriptionBusy = false;
    renderProxySubscription(proxySubscription);
  }
}

async function saveProxySubscription(event) {
  event.preventDefault();
  if (proxySubscriptionBusy) return;
  const url = $("#proxy-subscription-url").value.trim();
  const intervalHours = Number($("#proxy-subscription-interval").value || 0);
  const userAgent = $("#proxy-subscription-agent").value.trim();
  if (!url) {
    notice("请填写 Clash 订阅地址", "error");
    return;
  }
  proxySubscriptionBusy = true;
  renderProxySubscription(proxySubscription);
  try {
    const saved = await api("/api/proxy/subscription", {
      method: "PUT",
      body: JSON.stringify({ url, interval_hours: intervalHours, user_agent: userAgent }),
    });
    renderProxySubscription(saved.subscription || null);
    let result;
    try {
      result = await api("/api/proxy/subscription/refresh", { method: "POST" });
    } catch (error) {
      notice(`订阅已保存，但下载或应用失败：${error.message}`, "error");
      try {
        renderProxySubscription(await api("/api/proxy/subscription"));
      } catch (_) {}
      await loadProxyStatus();
      return;
    }
    renderProxySubscription(result.subscription || null);
    if (result.status) renderProxyStatus(result.status);
    notice("订阅已保存并更新 Clash 配置", "ok");
    void loadProxyOptions();
    refreshDeviceSoon();
  } catch (error) {
    notice(`保存订阅失败：${error.message}`, "error");
  } finally {
    proxySubscriptionBusy = false;
    renderProxySubscription(proxySubscription);
  }
}

async function removeProxySubscription() {
  if (proxySubscriptionBusy) return;
  const confirmed = await showModal({
    title: "移除 Clash 订阅",
    message: "移除后不会再自动下载更新；已下载的 config.yaml 和正在运行的代理保持不变。",
    confirmLabel: "移除订阅",
    danger: true,
  });
  if (!confirmed) return;
  proxySubscriptionBusy = true;
  renderProxySubscription(proxySubscription);
  try {
    const result = await api("/api/proxy/subscription", { method: "DELETE" });
    $("#proxy-subscription-url").value = "";
    $("#proxy-subscription-agent").value = "";
    $("#proxy-subscription-interval").value = 6;
    renderProxySubscription(result.subscription || null);
    notice("Clash 订阅已移除", "info");
    await loadProxyStatus();
  } catch (error) {
    notice(`移除订阅失败：${error.message}`, "error");
  } finally {
    proxySubscriptionBusy = false;
    renderProxySubscription(proxySubscription);
  }
}

const PROXY_MODE_LABELS = {
  rule: "规则模式",
  global: "全局模式",
  direct: "直连模式",
};

function renderProxyOptions(options) {
  proxyOptions = options || null;
  const status = $("#proxy-control-status");
  const list = $("#proxy-group-list");
  const modeSelect = $("#proxy-mode");
  const modeButton = $("#proxy-mode-apply");
  const rulesButton = $("#proxy-rules-update");
  const tunCheckbox = $("#proxy-tun-enabled");
  const available = Boolean(proxyOptions && proxyOptions.available);
  const locked = proxyOptionsBusy || !licenseAuthorized;
  const canUpdateRules = Boolean(
    (proxySubscription && proxySubscription.configured) ||
    (available && proxyOptions && proxyOptions.rule_source === "rule-providers"),
  );
  if (modeSelect) {
    modeSelect.disabled = locked || !available;
    if (available) modeSelect.value = proxyOptions.mode || "rule";
  }
  if (modeButton) modeButton.disabled = locked || !available;
  if (rulesButton) rulesButton.disabled = locked || !canUpdateRules;
  if (tunCheckbox) {
    tunCheckbox.checked = Boolean(proxyOptions && proxyOptions.tun_enabled);
    tunCheckbox.disabled = locked || !proxyOptions;
  }
  if (list) {
    list.replaceChildren();
    if (available) {
      const groups = Array.isArray(proxyOptions.groups) ? proxyOptions.groups : [];
      for (const group of groups) {
        if (group.selectable) {
          const field = document.createElement("label");
          field.className = "proxy-group-control";
          const caption = document.createElement("span");
          caption.textContent = `${group.name} · 节点/地区`;
          const select = document.createElement("select");
          select.dataset.proxyGroup = group.name;
          select.disabled = locked;
          const names = Array.isArray(group.options) ? group.options.slice() : [];
          if (group.now && !names.includes(group.now)) names.unshift(group.now);
          for (const name of names) {
            const option = document.createElement("option");
            option.value = name;
            option.textContent = name;
            select.append(option);
          }
          select.value = group.now || "";
          select.addEventListener("change", () => {
            void selectProxyGroup(group.name, select.value);
          });
          field.append(caption, select);
          list.append(field);
        } else {
          const info = document.createElement("div");
          info.className = "proxy-group-auto";
          const caption = document.createElement("span");
          caption.textContent = `${group.name} · 自动选择`;
          const value = document.createElement("strong");
          value.textContent = group.now || "--";
          info.append(caption, value);
          list.append(info);
        }
      }
    }
  }
  if (!status) return;
  if (proxyOptionsBusy) {
    status.textContent = "正在更新节点、模式或规则...";
    return;
  }
  if (!proxyOptions) {
    status.textContent = "尚未读取节点与规则状态";
    return;
  }
  if (!available) {
    status.textContent = proxyOptions.message || "Clash 代理未运行，启动后可选择节点/地区和代理模式";
    return;
  }
  const modeLabel = PROXY_MODE_LABELS[proxyOptions.mode] || proxyOptions.mode || "未知";
  const ruleText = proxyOptions.rule_count ? `规则 ${proxyOptions.rule_count} 条` : "规则数量未知";
  const providerText = proxyOptions.rule_provider_count ? ` · 规则集 ${proxyOptions.rule_provider_count} 个` : "";
  let sourceLabel = "规则内嵌在配置中";
  if (proxyOptions.rule_source === "subscription") sourceLabel = "规则随订阅更新";
  else if (proxyOptions.rule_source === "rule-providers") sourceLabel = "规则由规则集提供";
  const selectableCount = (proxyOptions.groups || []).filter((group) => group.selectable).length;
  const groupHint = selectableCount ? "" : " · 当前配置没有可手动选择的节点组";
  const tunLabel = proxyOptions.tun_enabled ? "TUN 已启用" : "TUN 未启用";
  status.textContent = `当前模式：${modeLabel} · ${tunLabel} · ${ruleText}${providerText} · ${sourceLabel}${groupHint}`;
}

async function loadProxyOptions() {
  if (proxyOptionsBusy) return;
  try {
    renderProxyOptions(await api("/api/proxy/options"));
  } catch (error) {
    const status = $("#proxy-control-status");
    if (status) status.textContent = `读取节点与规则状态失败：${error.message}`;
    renderProxyOptions(null);
  }
}

async function selectProxyGroup(group, name) {
  if (proxyOptionsBusy || !licenseAuthorized) return;
  proxyOptionsBusy = true;
  renderProxyOptions(proxyOptions);
  try {
    const result = await api("/api/proxy/selection", {
      method: "POST",
      body: JSON.stringify({ group, name }),
    });
    proxyOptionsBusy = false;
    renderProxyOptions(result.options || null);
    notice(`${group} 已切换到 ${name}`, "ok");
    refreshDeviceSoon();
  } catch (error) {
    proxyOptionsBusy = false;
    notice(`切换节点失败：${error.message}`, "error");
    await loadProxyOptions();
  } finally {
    proxyOptionsBusy = false;
    renderProxyOptions(proxyOptions);
  }
}

async function applyProxyMode() {
  if (proxyOptionsBusy || !licenseAuthorized) return;
  const mode = $("#proxy-mode").value;
  if (!mode) return;
  proxyOptionsBusy = true;
  renderProxyOptions(proxyOptions);
  try {
    const result = await api("/api/proxy/mode", {
      method: "POST",
      body: JSON.stringify({ mode }),
    });
    proxyOptionsBusy = false;
    renderProxyOptions(result.options || null);
    notice(`代理模式已切换为${PROXY_MODE_LABELS[mode] || mode}`, "ok");
    refreshDeviceSoon();
  } catch (error) {
    proxyOptionsBusy = false;
    notice(`切换代理模式失败：${error.message}`, "error");
    await loadProxyOptions();
  } finally {
    proxyOptionsBusy = false;
    renderProxyOptions(proxyOptions);
  }
}

async function updateProxyRulesFromUI() {
  if (proxyOptionsBusy || !licenseAuthorized) return;
  proxyOptionsBusy = true;
  renderProxyOptions(proxyOptions);
  try {
    const response = await api("/api/proxy/rules/update", { method: "POST" });
    const result = response.result || {};
    if (result.status) renderProxyStatus(result.status);
    const message = result.source === "subscription"
      ? "规则已随订阅更新"
      : result.source === "rule-providers"
        ? `已更新 ${result.providers || 0} 个规则集`
        : "规则已更新";
    proxyOptionsBusy = false;
    notice(message, "ok");
    await loadProxySubscription(false);
    await loadProxyOptions();
    refreshDeviceSoon();
  } catch (error) {
    proxyOptionsBusy = false;
    notice(`规则更新失败：${error.message}`, "error");
    await loadProxyOptions();
  } finally {
    proxyOptionsBusy = false;
    renderProxyOptions(proxyOptions);
  }
}

async function setProxyTUNEnabled(enabled) {
  if (proxyOptionsBusy || !licenseAuthorized) return;
  proxyOptionsBusy = true;
  renderProxyOptions(proxyOptions);
  try {
    const result = await api("/api/proxy/tun", {
      method: "POST",
      body: JSON.stringify({ enabled }),
    });
    proxyOptionsBusy = false;
    if (result.status) renderProxyStatus(result.status);
    renderProxyOptions(result.options || null);
    notice(enabled ? "TUN 源头接管已启用" : "TUN 源头接管已关闭", "ok");
    refreshDeviceSoon();
  } catch (error) {
    proxyOptionsBusy = false;
    notice(`TUN 设置失败：${error.message}`, "error");
    await loadProxyStatus();
  } finally {
    proxyOptionsBusy = false;
    renderProxyOptions(proxyOptions);
  }
}

async function loadWifiStatus() {
  try {
    renderWifiStatus(await api("/api/wifi/status"));
  } catch (error) {
    $("#wifi-status").textContent = `读取 Wi-Fi 状态失败：${error.message}`;
  }
}

function setDeviceInfoPolling(enabled) {
  if (enabled) {
    if (deviceInfoTimer) return;
    deviceInfoTimer = window.setInterval(() => {
      if (licenseAuthorized && $("#device").classList.contains("active")) {
        void loadDeviceInfo({ quiet: true });
      }
    }, 4000);
    return;
  }
  if (deviceInfoTimer) {
    window.clearInterval(deviceInfoTimer);
    deviceInfoTimer = null;
  }
}

function refreshDeviceSoon() {
  for (const delay of [300, 1200, 3000]) {
    window.setTimeout(() => {
      if (licenseAuthorized && $("#device").classList.contains("active")) {
        void loadDeviceInfo({ quiet: true });
      }
    }, delay);
  }
}

async function setAutoTakeoverEnabled(enabled) {
  if (autoTakeoverBusy || !licenseAuthorized) return;
  const confirmed = await showModal(enabled ? {
    title: "开启全自动接管模式",
    message: "开启后会自动把模块切到 usbnet=1（4G + 短信），并在配置启用 TUN 时启动 Clash。模块可能短暂重新枚举，云端管理连接也可能受影响。",
    confirmLabel: "开启接管",
  } : {
    title: "关闭全自动接管模式",
    message: "关闭后不会自动切回 USB 模式，也不会停止当前运行的 Clash；之后可手动控制。",
    confirmLabel: "关闭接管",
    danger: true,
  });
  if (!confirmed) return;
  autoTakeoverBusy = true;
  renderAutoTakeover(autoTakeoverStatus);
  try {
    const result = await api("/api/auto-takeover", {
      method: "POST",
      body: JSON.stringify({ enabled: Boolean(enabled) }),
    });
    renderAutoTakeover(result);
    notice(
      enabled ? "全自动接管已开启，正在应用" : "全自动接管已关闭；当前网络状态保持不变",
      enabled ? "ok" : "info",
    );
    void loadStatus();
    refreshDeviceSoon();
  } catch (error) {
    notice(`自动接管设置失败：${error.message}`, "error");
    try {
      renderAutoTakeover(await api("/api/auto-takeover"));
    } catch (_) {}
  } finally {
    autoTakeoverBusy = false;
    renderAutoTakeover(autoTakeoverStatus);
  }
}

async function setProxyEnabled(enabled) {
  if (proxyBusy || !licenseAuthorized || !proxyStatus) return;
  if (enabled && !proxyStatus.binary_found) {
    notice("未找到 mihomo/Clash 核心，请先安装核心", "error");
    return;
  }
  if (enabled && !proxyStatus.config_exists) {
    notice("请先上传 Clash YAML 配置或更新订阅", "error");
    return;
  }
  const confirmed = await showModal(enabled ? {
    title: "启动 Clash 源头代理",
    message: proxyStatus.config_tun
      ? "当前配置启用了 TUN：启动后主机全部流量会被接管，云端管理连接也可能受到影响。"
      : "当前配置未启用 TUN：只会开放本地代理端口，不会自动接管全部流量。",
    confirmLabel: "启动代理",
  } : {
    title: "停止 Clash 代理",
    message: "停止后，使用该代理的流量会恢复为系统默认路由。",
    confirmLabel: "停止代理",
    danger: true,
  });
  if (!confirmed) return;
  proxyBusy = true;
  renderProxyControls();
  try {
    const result = await api(enabled ? "/api/proxy/on" : "/api/proxy/off", { method: "POST" });
    renderProxyStatus(result.status || null);
    notice(enabled ? "Clash 代理已启动" : "Clash 代理已停止", enabled ? "ok" : "info");
    void loadProxyOptions();
    if (enabled) void loadStatus();
    refreshDeviceSoon();
  } catch (error) {
    notice(`代理控制失败：${error.message}`, "error");
    await loadProxyStatus();
  } finally {
    proxyBusy = false;
    renderProxyControls();
  }
}

function formatTrafficBytes(value) {
  const bytes = Math.max(0, Number(value || 0));
  const units = ["B", "KB", "MB", "GB", "TB"];
  let amount = bytes;
  let unit = 0;
  while (amount >= 1024 && unit < units.length - 1) {
    amount /= 1024;
    unit += 1;
  }
  const digits = unit === 0 ? 0 : (amount >= 100 ? 0 : amount >= 10 ? 1 : 2);
  return `${amount.toFixed(digits)} ${units[unit]}`;
}

async function loadNetworkTraffic() {
  if (networkTrafficInFlight) return;
  networkTrafficInFlight = true;
  try {
    const sample = await api("/api/network/traffic");
    if (!sample.available) {
      networkTrafficPrevious = null;
      setValue("#traffic-rx-rate", "--", "muted");
      setValue("#traffic-tx-rate", "--", "muted");
      setValue("#traffic-session-rx", "--", "muted");
      setValue("#traffic-session-tx", "--", "muted");
      setValue("#traffic-session-total", "--", "muted");
      return;
    }

    let rxRate = 0;
    let txRate = 0;
    const previous = networkTrafficPrevious;
    if (previous && previous.interface === sample.interface) {
      const elapsed = (Number(sample.sampled_at_ms) - Number(previous.sampled_at_ms)) / 1000;
      if (elapsed > 0) {
        rxRate = Math.max(0, Number(sample.rx_bytes) - Number(previous.rx_bytes)) / elapsed;
        txRate = Math.max(0, Number(sample.tx_bytes) - Number(previous.tx_bytes)) / elapsed;
      }
    }
    networkTrafficPrevious = sample;
    setValue("#traffic-rx-rate", `${formatTrafficBytes(rxRate)}/s`, "neutral");
    setValue("#traffic-tx-rate", `${formatTrafficBytes(txRate)}/s`, "neutral");
    setValue("#traffic-session-rx", formatTrafficBytes(sample.session_rx_bytes), "neutral");
    setValue("#traffic-session-tx", formatTrafficBytes(sample.session_tx_bytes), "neutral");
    setValue("#traffic-session-total", formatTrafficBytes(sample.session_total_bytes), "emphasis");
    $("#traffic-session-total").title = "本次启动期间的下载与上传流量之和；关闭 DJI4SIM 后清零";
  } catch (error) {
    setValue("#traffic-rx-rate", "--", "muted");
    setValue("#traffic-tx-rate", "--", "muted");
    setValue("#traffic-session-total", "--", "muted");
  } finally {
    networkTrafficInFlight = false;
  }
}

function setNetworkTrafficPolling(enabled) {
  clearInterval(networkTrafficTimer);
  networkTrafficTimer = null;
  if (!enabled) {
    networkTrafficPrevious = null;
    return;
  }
  void loadNetworkTraffic();
  networkTrafficTimer = setInterval(loadNetworkTraffic, 1000);
}

async function waitForWorkMode(expectedMode, timeoutMs = 70000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 1500));
    try {
      const current = await api("/api/status");
      if (Number(current.usbnet_mode) === Number(expectedMode)) {
        return true;
      }
    } catch (_) {
      // The service can be temporarily unavailable while the USB device re-enumerates.
    }
  }
  return false;
}

async function setUSBNetMode(mode) {
  const label = `模式 ${mode}`;
  const confirmed = await showModal({
    title: `切换到${label}`,
    message: `将写入 usbnet=${mode}；模块会重新枚举 USB，服务会自动恢复。`,
    confirmLabel: "继续切换",
  });
  if (!confirmed) return;
  try {
    const result = await api("/api/network/usbnet", {
      method: "POST",
      body: JSON.stringify({ mode }),
    });
    notice(`usbnet 已写入 ${result.mode}，等待模块重新枚举...`);
    const ready = await waitForWorkMode(mode);
    if (!ready) throw new Error("等待模块恢复超时，请稍后手动刷新");
    await Promise.all([loadStatus(), loadNetwork()]);
    notice(`${label}已启用`);
  } catch (error) {
    notice(error.message);
  }
}

async function switchWorkMode(mode, label) {
  const confirmed = await showModal({
    title: `切换到${label}`,
    message: `将写入 usbnet=${mode}；模块会重新枚举 USB，服务会自动恢复。`,
    confirmLabel: "确认切换",
  });
  if (!confirmed) return;
  const status = $("#workmode-status");
  const buttons = [$("#workmode-sms"), $("#workmode-auto")].filter(Boolean);
  buttons.forEach((item) => { item.disabled = true; });
  status.hidden = false;
  status.textContent = `正在切到${label}...`;
  try {
    const result = await api("/api/network/usbnet", {
      method: "POST",
      body: JSON.stringify({ mode }),
    });
    status.textContent = `usbnet 已写入 ${result.mode}，等待模块重新枚举...`;
    const ready = await waitForWorkMode(mode);
    if (!ready) throw new Error("等待模块恢复超时，请稍后手动刷新");
    await Promise.all([loadStatus(), loadNetwork(), loadSMS()]);
    status.textContent = `${label}已启用。`;
    notice(`已切换到${label}`);
  } catch (error) {
    status.hidden = false;
    status.textContent = `${label}切换失败：${error.message}`;
    notice(error.message);
  } finally {
    buttons.forEach((item) => { item.disabled = false; });
  }
}

async function switchAutoMode() {
  const confirmed = await showModal({
    title: "切换到自动模式",
    message: "自动模式使用 usbnet=1（ECM）：短信通过 AT 通道自动接收，4G 上网同时可用。若当前不是该模式，模块会短暂重新枚举。",
    confirmLabel: "启用自动模式",
  });
  if (!confirmed) return;
  const status = $("#workmode-status");
  const buttons = [$("#workmode-sms"), $("#workmode-auto")].filter(Boolean);
  buttons.forEach((item) => { item.disabled = true; });
  status.hidden = false;
  status.textContent = "正在启用自动模式...";
  try {
    const result = await api("/api/network/auto", { method: "POST" });
    if (result.changed) {
      status.textContent = "usbnet 已写入 1，等待模块重新枚举...";
      const ready = await waitForWorkMode(1);
      if (!ready) throw new Error("等待模块恢复超时，请稍后手动刷新");
    }
    await Promise.all([loadStatus(), loadNetwork(), loadSMS()]);
    status.textContent = result.changed ? "自动模式已启用。" : "当前已经是自动模式。";
    notice(result.changed ? "已切换到自动模式" : "当前已经是自动模式");
  } catch (error) {
    status.textContent = `自动模式切换失败：${error.message}`;
    notice(error.message);
  } finally {
    buttons.forEach((item) => { item.disabled = false; });
  }
}

async function rebootModule() {
  const confirmed = await showModal({
    title: "重启模块",
    message: "模块会重新枚举 USB，网页可能短暂断开。",
    confirmLabel: "确认重启",
  });
  if (!confirmed) return;
  try {
    await api("/api/network/reboot-module", { method: "POST" });
    notice("模块正在重启，稍后刷新状态");
    setTimeout(loadStatus, 8000);
    setTimeout(loadNetwork, 12000);
  } catch (error) {
    notice(error.message);
  }
}

async function loadESIM() {
  if (!licenseAuthorized) {
    $("#esim-status").textContent = "设备未授权，仅可使用上网功能";
    return;
  }
  const list = $("#esim-list");
  const status = $("#esim-status");
  const download = $("#esim-download-section");
  const runtime = $("#esim-runtime-section");
  const profilePanel = $("#esim-profile-panel");
  const phonebook = $("#esim-phonebook-section");
  $("#esim-chip").hidden = true;
  $("#esim-chip").replaceChildren();
  runtime.hidden = true;
  download.hidden = false;
  profilePanel.hidden = false;
  phonebook.hidden = false;
  list.className = "list empty";
  list.textContent = "正在读取 eUICC";
  status.textContent = "正在通过 AT+CCHO/CGLA 读取 eUICC/eSIM 卡片";
  try {
    const overview = await api("/api/esim");
    if (overview.card_type === "physical_sim") {
      status.textContent = overview.message;
      list.textContent = overview.message;
      download.hidden = true;
      profilePanel.hidden = true;
      phonebook.hidden = true;
      setESIMHealthPolling(false);
      return;
    }
    const notesResponse = await api("/api/esim/module-notes");
    const notes = notesResponse.notes || {};
    const profiles = profileRows(overview);
    const eidRows = renderESIMEIDList(overview);
    const eidPanel = renderESIMEIDPanel(eidRows);
    renderESIMChip(overview);
    const profileCount = profiles.length;
    const eidCount = esimEIDRows(overview).length;
    const active = activeProfile(profiles);
    status.textContent = active
      ? `已读取：${eidCount} 个 eUICC，${profileCount} 个 Profile · 当前使用 ${profileDisplayName(active)}`
      : `已读取：${eidCount} 个 eUICC，${profileCount} 个 Profile · 未发现已启用 Profile`;
    if (!profiles.length) {
      if (eidRows.length) {
        list.className = "list";
        list.replaceChildren(eidPanel);
        return;
      }
      list.textContent = "未发现 eUICC/eSIM 卡片参数";
      return;
    }
    list.className = "list";
    const profileItems = profiles.map((profile) => {
      const note = notes[profile.iccid] || {};
      const row = document.createElement("article");
      row.className = `item esim-profile ${profile.state === 1 ? "active" : ""}`;
      const name = document.createElement("strong");
      name.textContent = note.label || profileDisplayName(profile);
      const detail = document.createElement("p");
      detail.textContent = [
        note.label && note.label !== profileDisplayName(profile) ? `卡内名称：${profileDisplayName(profile)}` : "",
        profile.service_provider_name ? `服务商：${profile.service_provider_name}` : "",
        profile.class_text ? `类型：${profile.class_text}` : "",
        note.tags ? `标签：${note.tags}` : "",
      ].filter(Boolean).join("\n");
      const metadata = document.createElement("div");
      metadata.className = "profile-metadata";
      if (note.phone) {
        const phoneRow = document.createElement("div");
        phoneRow.className = "profile-identifier-row";
        const phone = document.createElement("code");
        phone.className = "profile-iccid";
        phone.textContent = `模块号码 ${maskPhoneNumber(note.phone)}`;
        const revealPhone = document.createElement("button");
        revealPhone.className = "secondary compact profile-toggle-button";
        revealPhone.type = "button";
        revealPhone.textContent = "显示";
        revealPhone.addEventListener("click", () => {
          const hidden = revealPhone.textContent === "显示";
          phone.textContent = `模块号码 ${hidden ? note.phone : maskPhoneNumber(note.phone)}`;
          revealPhone.textContent = hidden ? "隐藏" : "显示";
        });
        const copyPhone = document.createElement("button");
        copyPhone.className = "secondary compact profile-copy-button";
        copyPhone.type = "button";
        copyPhone.textContent = "复制号码";
        copyPhone.addEventListener("click", () => copyIdentifier(note.phone, "模块号码"));
        phoneRow.append(phone, revealPhone, copyPhone);
        metadata.append(phoneRow);
      }
      if (profile.iccid) {
        const iccidRow = document.createElement("div");
        iccidRow.className = "profile-identifier-row";
        const iccid = document.createElement("code");
        iccid.className = "profile-iccid";
        iccid.textContent = `ICCID ${maskIdentifier(profile.iccid)}`;
        const reveal = document.createElement("button");
        reveal.className = "secondary compact profile-toggle-button";
        reveal.type = "button";
        reveal.textContent = "显示";
        reveal.addEventListener("click", () => {
          const hidden = reveal.textContent === "显示";
          iccid.textContent = `ICCID ${hidden ? profile.iccid : maskIdentifier(profile.iccid)}`;
          reveal.textContent = hidden ? "隐藏" : "显示";
        });
        const copy = document.createElement("button");
        copy.className = "secondary compact profile-copy-button";
        copy.type = "button";
        copy.textContent = "复制 ICCID";
        copy.addEventListener("click", () => copyIdentifier(profile.iccid, "ICCID"));
        iccidRow.append(iccid, reveal, copy);
        metadata.append(iccidRow);
      }
      const actionBox = document.createElement("div");
      actionBox.className = "profile-actions";
      if (profile.state !== 1) {
        const button = document.createElement("button");
        button.className = "compact";
        button.textContent = "启用";
        button.addEventListener("click", async () => {
          const label = profileDisplayName(profile);
          const confirmed = await showModal({
            title: "启用 Profile",
            message: `确定启用 ${label} 吗？当前正在使用的 eSIM Profile 会被切换。`,
            confirmLabel: "启用",
          });
          if (!confirmed) {
            return;
          }
          button.disabled = true;
          button.textContent = "切换中";
          try {
            const result = await api("/api/esim/switch", {
              method: "POST",
              body: JSON.stringify({ iccid: profile.iccid, aid: profile.aid || "" }),
            });
            if (result.module_reboot_requested) {
              status.textContent = `已切换到 ${label}；模块正在重启，等待新 Profile 接管（约 ${result.reconnect_wait_seconds || 10} 秒）`;
              notice(`已切换 ${label}，模块正在重新读取新卡`);
              setTimeout(async () => {
                await loadESIM();
                await loadStatus();
              }, (result.reconnect_wait_seconds || 10) * 1000);
            } else {
              status.textContent = `Profile 已切换到 ${label}，但模块重启未确认：${result.module_reboot_warning || "请手动重启后再读取号码"}`;
              notice("Profile 已切换，模块重启未确认");
              await loadESIM();
            }
          } catch (error) {
            status.textContent = `切换失败：${error.message}`;
            notice(error.message);
            button.disabled = false;
            button.textContent = "启用";
          }
        });
        actionBox.append(button);
      } else {
        const button = document.createElement("button");
        button.className = "secondary compact";
        button.type = "button";
        button.textContent = "启用";
        button.disabled = true;
        actionBox.append(button);
      }
      const rename = document.createElement("button");
      rename.className = "secondary compact";
      rename.type = "button";
      rename.textContent = "改名";
      rename.addEventListener("click", async () => {
        const values = await showModal({
          title: "修改 Profile 名称",
          message: "名称将写入 eUICC 卡片内部的 Profile nickname。",
          confirmLabel: "保存",
          fields: [{ name: "name", label: "Profile 名称", value: profileDisplayName(profile), required: true }],
        });
        if (!values?.name) return;
        rename.disabled = true;
        try {
          await api("/api/esim/profile", { method: "PATCH", body: JSON.stringify({ iccid: profile.iccid, aid: profile.aid || "", name: values.name }) });
          notice("Profile 名称已修改");
          await loadESIM();
        } catch (error) { notice(error.message); } finally { rename.disabled = false; }
      });
      const localNote = document.createElement("button");
      localNote.className = "secondary compact";
      localNote.type = "button";
      localNote.textContent = "模块资料";
      localNote.addEventListener("click", () => editProfileNote(profile, note));
      const remove = document.createElement("button");
      remove.className = "secondary danger compact";
      remove.type = "button";
      remove.textContent = "删除";
      remove.disabled = profile.state === 1;
      remove.addEventListener("click", async () => {
        const last4 = String(profile.iccid || "").slice(-4);
        const values = await showModal({
          title: "删除 Profile",
          message: `删除不可恢复。请输入 ICCID 后四位 ${last4} 确认。`,
          confirmLabel: "删除",
          danger: true,
          fields: [{ name: "confirmation", label: "ICCID 后四位", required: true }],
        });
        if (!values) return;
        if (values.confirmation !== last4) {
          notice("ICCID 后四位不匹配，未执行删除");
          return;
        }
        remove.disabled = true;
        try {
          await api("/api/esim/profile", { method: "DELETE", body: JSON.stringify({ iccid: profile.iccid, aid: profile.aid || "" }) });
          notice("Profile 已删除");
          await loadESIM();
        } catch (error) { notice(error.message); } finally { remove.disabled = false; }
      });
      actionBox.append(localNote, rename, remove);
      const description = document.createElement("div");
      description.className = "profile-description";
      description.append(detail, metadata);
      row.append(name, description, actionBox);
      return row;
    });
    list.replaceChildren(...(eidPanel ? [eidPanel] : []), ...profileItems);
    void loadESIMHealth();
    setESIMHealthPolling(true);
  } catch (error) {
    status.textContent = `读取失败：${error.message}`;
    list.textContent = error.message;
    setESIMHealthPolling(false);
  }
}

document.querySelectorAll(".tab").forEach((tab) => {
  tab.addEventListener("click", () => {
    document.querySelectorAll(".tab, .view").forEach((el) => el.classList.remove("active"));
    tab.classList.add("active");
    document.querySelectorAll(".tab").forEach((item) => {
      item.setAttribute("aria-selected", String(item === tab));
    });
    $(`#${tab.dataset.view}`).classList.add("active");
    if (tab.dataset.view === "esim") loadESIM();
    else setESIMHealthPolling(false);
    if (tab.dataset.view === "network") loadNetwork();
    if (tab.dataset.view === "calls") void loadCalls();
    if (tab.dataset.view === "device") {
      setDeviceInfoPolling(true);
      void loadDeviceInfo();
      void loadProxySubscription(true);
      void loadProxyOptions();
    } else {
      setDeviceInfoPolling(false);
    }
  });
});

$("#esim-download-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const confirmed = await showModal({
    title: "下载新的 Profile",
    message: "将向 SM-DP+ 服务器下载并写入新的 eSIM Profile。写入期间请勿拔出模块。",
    confirmLabel: "开始下载",
  });
  if (!confirmed) return;
  const button = event.currentTarget.querySelector("button[type=submit]");
  const status = $("#esim-download-status");
  button.disabled = true;
  status.textContent = "正在下载并写入 Profile，请勿拔出模块...";
  try {
    const result = await api("/api/esim/download", { method: "POST", body: JSON.stringify({
      smdp: $("#esim-smdp").value, matching_id: $("#esim-matching-id").value,
      confirmation_code: $("#esim-confirmation-code").value, imei: $("#esim-imei").value, aid: $("#esim-aid").value,
    }) });
    status.textContent = result.message || "Profile 下载完成，正在重新读取卡片";
    notice("Profile 下载完成");
    await loadESIM();
  } catch (error) { status.textContent = `下载失败：${error.message}`; notice(error.message); } finally { button.disabled = false; }
});

$("#send-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = event.submitter;
  const originalLabel = button.textContent;
  button.disabled = true;
  button.textContent = "发送中";
  try {
    const result = await api("/api/sms/send", {
      method: "POST",
      body: JSON.stringify({ phone: $("#phone").value, message: $("#message").value }),
    });
    $("#message").value = "";
    const segments = Number(result.segments || 1);
    notice(segments > 1 ? `短信已发送（${segments} 个分片）` : "短信已发送");
  } catch (error) {
    notice(error.message);
  } finally {
    button.disabled = false;
    button.textContent = originalLabel;
  }
});

$("#at-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const output = $("#at-output");
  output.textContent = "执行中";
  try {
    const result = await api("/api/at", {
      method: "POST",
      body: JSON.stringify({ command: $("#at-command").value }),
    });
    output.textContent = result.response || "OK";
  } catch (error) {
    output.textContent = error.message;
  }
});

$("#refresh").addEventListener("click", async () => {
  await Promise.all([loadStatus(), loadSMS()]);
  notice("状态已刷新");
});
$("#refresh-sms").addEventListener("click", async () => {
  const button = $("#refresh-sms");
  button.disabled = true;
  $("#sms-status").textContent = "正在读取短信...";
  try {
    const result = await api("/api/sms/refresh", { method: "POST" });
    await loadSMS();
    $("#sms-status").textContent = `短信读取完成：${result.count ?? "未知"} 条`;
    notice("短信读取完成");
  } catch (error) {
    $("#sms-status").textContent = `读取短信失败：${error.message}`;
    notice(error.message);
  } finally {
    button.disabled = false;
  }
});
$("#clear-module-sms").addEventListener("click", async () => {
  const confirmed = await showModal({
    title: "清空模块旧短信",
    message: "只会清空模块内部 ME 存储里的旧短信，不会删除 SIM 卡短信。",
    confirmLabel: "确认清空",
    danger: true,
  });
  if (!confirmed) return;
  const button = $("#clear-module-sms");
  button.disabled = true;
  $("#sms-status").textContent = "正在清空模块内部旧短信...";
  try {
    const result = await api("/api/sms/clear-module", { method: "POST" });
    $("#sms-status").textContent = `模块旧短信已清理：${result.before ?? 0} -> ${result.after ?? 0} 条`;
    await loadSMS();
    notice("模块旧短信已清理");
  } catch (error) {
    $("#sms-status").textContent = `清理模块旧短信失败：${error.message}`;
    notice(error.message);
  } finally {
    button.disabled = false;
  }
});
$("#refresh-esim").addEventListener("click", loadESIM);
$("#refresh-calls").addEventListener("click", () => void loadCalls());
$("#call-form").addEventListener("submit", (event) => { void dialCall(event); });
$("#call-answer").addEventListener("click", () => { void answerCall(); });
$("#call-hangup").addEventListener("click", () => { void hangupCall(); });
$("#call-banner-answer").addEventListener("click", () => { void answerCall(); });
$("#call-banner-hangup").addEventListener("click", () => { void hangupCall(); });
$("#probe-esim-phonebook").addEventListener("click", probeESIMPhonebook);
$("#refresh-network").addEventListener("click", loadNetwork);
$("#workmode-sms").addEventListener("click", () => switchWorkMode(0, "短信模式"));
$("#workmode-auto").addEventListener("click", () => switchAutoMode());
$("#check-4g-route").addEventListener("click", () =>
  runNetworkCheck("4G 出口", "/api/network/check-4g", $("#check-4g-route")));
$("#check-proxy-route").addEventListener("click", () =>
  runNetworkCheck("代理", "/api/network/check-proxy", $("#check-proxy-route")));
$("#usbnet-mode-0").addEventListener("click", () => setUSBNetMode(0));
$("#usbnet-mode-1").addEventListener("click", () => setUSBNetMode(1));
$("#usbnet-mode-2").addEventListener("click", () => setUSBNetMode(2));
$("#usbnet-mode-3").addEventListener("click", () => setUSBNetMode(3));
$("#reboot-module").addEventListener("click", rebootModule);
$("#refresh-device").addEventListener("click", () => void loadDeviceInfo());
$("#proxy-refresh").addEventListener("click", () => void loadProxyStatus());
$("#takeover-toggle").addEventListener("click", () => {
  void setAutoTakeoverEnabled(!autoTakeoverEnabled);
});
$("#proxy-toggle").addEventListener("click", () => {
  void setProxyEnabled(!(proxyStatus && proxyStatus.running));
});
$("#proxy-subscription-form").addEventListener("submit", saveProxySubscription);
$("#proxy-subscription-refresh").addEventListener("click", () => {
  void refreshProxySubscriptionFromUI();
});
$("#proxy-subscription-clear").addEventListener("click", () => {
  void removeProxySubscription();
});
$("#proxy-mode-apply").addEventListener("click", () => {
  void applyProxyMode();
});
$("#proxy-rules-update").addEventListener("click", () => {
  void updateProxyRulesFromUI();
});
$("#proxy-tun-enabled").addEventListener("change", (event) => {
  void setProxyTUNEnabled(Boolean(event.currentTarget.checked));
});
$("#proxy-config-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const file = $("#proxy-config-file").files && $("#proxy-config-file").files[0];
  if (!file) {
    notice("请选择 Clash YAML 配置文件");
    return;
  }
  const formData = new FormData();
  formData.append("file", file);
  const wasRunning = Boolean(proxyStatus && proxyStatus.running);
  try {
    const result = await apiForm("/api/proxy/config", formData);
    renderProxyStatus(result.status || null);
    void loadProxyOptions();
    $("#proxy-config-file").value = "";
    if (wasRunning) {
      notice("Clash 配置已保存；当前运行的代理需要先停止再启动才能应用新配置", "info");
    } else if (proxySubscription && proxySubscription.configured) {
      notice("Clash 配置已上传；当前已配置订阅，下次自动更新会覆盖此配置", "info");
    } else {
      notice("Clash 配置已上传", "ok");
    }
  } catch (error) {
    notice(`上传失败：${error.message}`, "error");
  }
});
$("#wifi-probe").addEventListener("click", async () => {
  try {
    renderWifiStatus(await api("/api/wifi/probe", { method: "POST" }));
    notice("Wi-Fi 能力探测完成");
  } catch (error) {
    notice(`探测失败：${error.message}`);
  }
});
$("#wifi-ap").addEventListener("click", async () => {
  const values = await showModal({
    title: "尝试开启 Wi-Fi 热点",
    message: "只有主机存在可用的 Wi-Fi 网卡时才可能成功；当前模块固件不提供可用 AP 命令。",
    confirmLabel: "尝试启动",
    fields: [
      { name: "ssid", label: "热点 SSID", value: "DJI4SIM-AP", required: true },
      { name: "password", label: "WPA2 密码（8-63 字符）", type: "password", required: true },
    ],
  });
  if (!values) return;
  try {
    const result = await api("/api/wifi/ap", {
      method: "POST",
      body: JSON.stringify({ ssid: values.ssid, password: values.password }),
    });
    const output = $("#wifi-ap-output");
    output.hidden = false;
    output.textContent = [result.message, result.output].filter(Boolean).join("\n");
    notice(result.message || (result.success ? "热点命令已执行" : "热点启动失败"));
    renderWifiStatus(await api("/api/wifi/status"));
  } catch (error) {
    const output = $("#wifi-ap-output");
    output.hidden = false;
    output.textContent = error.message;
    notice(`AP 启动失败：${error.message}`);
  }
});

loadStatus();
loadLicense();
setNetworkTrafficPolling(true);
setInterval(loadStatus, 10000);
setInterval(loadSMS, 5000);
setInterval(loadLicense, 10000);
