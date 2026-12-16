"use strict";
const $ = (s, r) => (r || document).querySelector(s);
const $$ = (s, r) => Array.from((r || document).querySelectorAll(s));
const mediaURL = (p) => "/media/" + p.split("/").map(encodeURIComponent).join("/");
const thumbURL = (p) => "/thumb?p=" + encodeURIComponent(p) + (LIB ? "&v=" + LIB.version : "");
const ICON_PLAY = '<svg viewBox="0 0 24 24"><path d="M8 5v14l11-7z"/></svg>';
const ICON_PAUSE = '<svg viewBox="0 0 24 24"><path d="M7 5h3.5v14H7zM13.5 5H17v14h-3.5z"/></svg>';

let code = "";
let S = null;
let ST = null;
let LIB = null;
let es = null;
let mediaTab = "images";
let viewDeck = null;
let viewPlaylist = null;
let dragging = null;

/* ---------- code / login ---------- */
(function readCode() {
  const u = new URL(location.href);
  const c = u.searchParams.get("code");
  if (c) {
    localStorage.setItem("pc-code", c);
    u.searchParams.delete("code");
    history.replaceState(null, "", u.pathname + u.search);
  }
  code = localStorage.getItem("pc-code") || "";
})();

let lockedOut = false;
async function checkCode() {
  try {
    const info = await (await fetch("/api/info?code=" + encodeURIComponent(code))).json();
    lockedOut = !!info.locked;
    return info.ok;
  } catch (e) {
    return false;
  }
}

async function start() {
  if (!(await checkCode())) {
    $("#login").classList.remove("hidden");
    $("#code-input").focus();
    return;
  }
  $("#login").classList.add("hidden");
  connect();
  loadLibrary();
  startMirror();
}

$("#login-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  code = $("#code-input").value.trim();
  if (await checkCode()) {
    localStorage.setItem("pc-code", code);
    $("#code-err").textContent = "";
    /* keep this phone's screen on: a tiny silent video playing in the page */
const keepAwake = $("#keepawake");
function wake() {
  const p = keepAwake.play();
  if (p && p.catch) p.catch(() => {});
}
document.addEventListener("pointerup", wake, { once: true });
document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") wake(); });

start();
  } else {
    $("#code-err").textContent = lockedOut
      ? "Too many wrong codes from this phone. Wait 5 minutes, then try again."
      : "That code doesn't match. It's shown in the black window on the laptop.";
  }
});

/* ---------- talking to the laptop ---------- */
function buzz() { if (navigator.vibrate) try { navigator.vibrate(8); } catch (e) {} }

const QUIET = new Set(["music.volume", "video.volume", "sound.volume", "settings", "music.seek", "video.seek"]);
async function api(action, extra) {
  if (!QUIET.has(action)) buzz();
  try {
    const r = await fetch("/api/cmd", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Remote-Code": code },
      body: JSON.stringify(Object.assign({ action }, extra || {})),
    });
    if (r.status === 401) { $("#login").classList.remove("hidden"); return; }
    const j = await r.json();
    if (!j.ok && j.error) toast(j.error.charAt(0).toUpperCase() + j.error.slice(1));
  } catch (e) {
    toast("Can't reach the laptop. Check the Wi-Fi.");
  }
}

function connect() {
  if (es) es.close();
  es = new EventSource("/api/events?code=" + encodeURIComponent(code));
  es.addEventListener("state", (e) => {
    S = JSON.parse(e.data);
    render();
  });
  es.addEventListener("status", (e) => {
    ST = JSON.parse(e.data);
    renderProgress();
  });
  es.addEventListener("library", loadLibrary);
  es.addEventListener("notice", (e) => toast(JSON.parse(e.data).text, 7000));
  es.onerror = () => { $("#top").classList.add("offline"); $("#tally-text").textContent = "No connection"; };
}

async function loadLibrary() {
  try {
    const r = await fetch("/api/library?code=" + encodeURIComponent(code));
    if (!r.ok) return;
    LIB = await r.json();
    buildLibraryViews();
    render();
  } catch (e) {}
}

let toastTimer;
function toast(msg, ms) {
  const t = $("#toast");
  t.textContent = msg;
  t.classList.add("on");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.remove("on"), ms || 2400);
}

/* ---------- program monitor (live mirror of the screen) ---------- */
function startMirror() {
  const f = $("#mirror");
  if (!f.src) f.src = "/show?mirror=1&code=" + encodeURIComponent(code);
  fitMirror();
}
function fitMirror() {
  const glass = $(".monitor-glass");
  $("#mirror").style.transform = "scale(" + glass.clientWidth / 1280 + ")";
}
window.addEventListener("resize", fitMirror);
if (window.ResizeObserver) new ResizeObserver(fitMirror).observe($(".monitor-glass"));
$("#monitor").addEventListener("click", () => {
  if (window.matchMedia("(min-width: 1100px)").matches) return;
  $("#top").classList.toggle("big");
  localStorage.setItem("pc-big", $("#top").classList.contains("big") ? "1" : "");
  fitMirror();
});
if (localStorage.getItem("pc-big")) $("#top").classList.add("big");

/* slim bar once the big header is scrolled away */
const dismissed = new Set();
$("#alerts").addEventListener("click", (e) => {
  const x = e.target.closest(".alert-x");
  if (!x) return;
  dismissed.add(x.dataset.k);
  render();
});
if (window.IntersectionObserver) {
  new IntersectionObserver((en) => {
    const gone = !en[0].isIntersecting;
    $("#slim").classList.toggle("on", gone);
    $("#slim-black").tabIndex = gone ? 0 : -1;
    $("#slim").setAttribute("aria-hidden", gone ? "false" : "true");
  }, { rootMargin: "-64px 0px 0px 0px" }).observe($(".top-grid"));
}
$("#mini-title").addEventListener("click", () => showTab("music"));

/* ---------- helpers ---------- */
const fmt = (s) => {
  s = Math.max(0, Math.floor(s || 0));
  const m = Math.floor(s / 60);
  return m + ":" + String(s % 60).padStart(2, "0");
};
const baseName = (p) => (p || "").split("/").pop().replace(/\.[^.]+$/, "");
function nameOf(p) {
  if (!LIB || !p) return baseName(p);
  const song = LIB.music.find((x) => x.path === p);
  if (song) return clean(song.title || song.name);
  for (const k of ["music", "videos", "images", "sounds"]) {
    const f = LIB[k].find((x) => x.path === p);
    if (f) return k === "sounds" ? clean(f.name) : f.name;
  }
  return baseName(p);
}
function describe(item) {
  if (!item) return null;
  if (item.kind === "slide") return item.deck + ", slide " + (item.index + 1) + " of " + item.total;
  return nameOf(item.path);
}
function clean(name) {
  const s = String(name || "");
  return s.replace(/^(?:\d{1,3}\s*[-._)]|0\d{0,2}\s)\s*(?=\S)/, "") || s;
}
function matches(name, q) {
  return !q || String(name).toLowerCase().includes(q);
}
function el(tag, cls, html) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (html != null) e.innerHTML = html;
  return e;
}
function esc(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}
function setSwitch(id, on) { $("#" + id).setAttribute("aria-checked", on ? "true" : "false"); }
function setPressed(id, on) { $("#" + id).setAttribute("aria-pressed", on ? "true" : "false"); }

/* ---------- tabs ---------- */
const tabScroll = {};
let curTab = null;
function showTab(name) {
  if (!$('.view[data-view="' + name + '"]')) name = "screen";
  if (curTab) tabScroll[curTab] = window.scrollY;
  curTab = name;
  $$("#tabs button").forEach((b) => {
    b.classList.toggle("on", b.dataset.tab === name);
    if (b.dataset.tab === name) b.setAttribute("aria-current", "page"); else b.removeAttribute("aria-current");
  });
  $$(".view").forEach((v) => v.classList.toggle("on", v.dataset.view === name));
  localStorage.setItem("pc-tab", name);
  window.scrollTo(0, tabScroll[name] || 0);
}
$$("#tabs button").forEach((b) => b.addEventListener("click", () => showTab(b.dataset.tab)));
showTab(localStorage.getItem("pc-tab") || "screen");

document.addEventListener("click", (e) => {
  const b = e.target.closest("[data-act]");
  if (!b) return;
  e.preventDefault();
  api(b.dataset.act);
});

/* swipe the big slide to change slides */
(function swipe() {
  const stage = $("#stage-cur");
  let x0 = null, y0 = 0;
  stage.addEventListener("pointerdown", (e) => { x0 = e.clientX; y0 = e.clientY; });
  stage.addEventListener("pointerup", (e) => {
    if (x0 === null) return;
    const dx = e.clientX - x0, dy = e.clientY - y0;
    x0 = null;
    if (Math.abs(dx) > 40 && Math.abs(dx) > Math.abs(dy) * 1.5) api(dx < 0 ? "slide.next" : "slide.prev");
  });
  stage.addEventListener("pointercancel", () => { x0 = null; });
  stage.style.touchAction = "pan-y";
})();

/* keyboard shortcuts on computers */
document.addEventListener("keydown", (e) => {
  if (e.ctrlKey || e.metaKey || e.altKey) return;
  const t = e.target;
  if (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT" || t.isContentEditable)) return;
  if (!$("#sheet").classList.contains("hidden") || !$("#help").classList.contains("hidden")) {
    if (e.key === "Escape") { closeSheet(); closeHelp(); }
    return;
  }
  const k = e.key.toLowerCase();
  if (k === "arrowright" || k === "pagedown") api("slide.next");
  else if (k === "arrowleft" || k === "pageup") api("slide.prev");
  else if (k === "b") api("black");
  else if (k === "m") api("music.toggle");
  else if (k === "n") api("music.next");
  else return;
  e.preventDefault();
});

$("#m-repeat").addEventListener("click", () => {
  const cur = (S && S.music.repeat) || "off";
  toast(cur === "off" ? "Repeat all" : cur === "all" ? "Repeat one song" : "Repeat off", 1400);
});
$("#m-shuffle").addEventListener("click", () => toast(S && S.music.shuffle ? "Shuffle off" : "Shuffle on", 1400));

$("#stop-all").addEventListener("click", () => {
  if (confirm("Stop the music, video and sounds, and clear the screen?")) api("stop.all");
});
const openHelp = () => $("#help").classList.remove("hidden");
const closeHelp = () => $("#help").classList.add("hidden");
$("#btn-help").addEventListener("click", openHelp);
$("#help-close").addEventListener("click", closeHelp);
$("#help .sheet-back").addEventListener("click", closeHelp);

/* ---------- sliders ---------- */
function bindSlider(id, onSend, fmtFn) {
  const input = $("#" + id), out = $("#" + id + "-n");
  let timer = null;
  input.addEventListener("input", () => {
    input.dataset.busy = "1";
    out.textContent = fmtFn(input.value);
    clearTimeout(timer);
    timer = setTimeout(() => onSend(parseFloat(input.value)), 60);
  });
  input.addEventListener("change", () => {
    onSend(parseFloat(input.value));
    setTimeout(() => { input.dataset.busy = ""; }, 400);
  });
}
function setSlider(id, v, fmtFn) {
  const input = $("#" + id), out = $("#" + id + "-n");
  if (input.dataset.busy === "1") return;
  input.value = v;
  out.textContent = fmtFn(v);
}
const pct = (v) => Math.round(v) + "%";
const secs = (v) => (+v === 0 ? "Off" : (+v).toFixed(1).replace(/\.0$/, "") + " s");
bindSlider("m-vol", (v) => api("music.volume", { value: v }), pct);
bindSlider("video-vol", (v) => api("video.volume", { value: v }), pct);
bindSlider("snd-vol", (v) => api("sound.volume", { value: v }), pct);
bindSlider("set-fade", (v) => api("settings", { key: "fade", value: v }), secs);
bindSlider("set-xf", (v) => api("settings", { key: "crossfade", value: v }), secs);
bindSlider("set-ducklvl", (v) => api("settings", { key: "duckLevel", value: v }), pct);
$("#set-duck").addEventListener("click", () => api("settings", { key: "duck" }));
$$("#set-after button").forEach((b) => b.addEventListener("click", () => api("settings", { key: "afterVideo", str: b.dataset.v })));

/* seek bars */
function bindSeek(id, getDur, send) {
  const bar = $("#" + id);
  const pos = (e) => {
    const r = bar.getBoundingClientRect();
    return Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
  };
  bar.addEventListener("pointerdown", (e) => {
    dragging = id;
    bar.setPointerCapture(e.pointerId);
    $(".bar", bar).style.width = pos(e) * 100 + "%";
  });
  bar.addEventListener("pointermove", (e) => { if (dragging === id) $(".bar", bar).style.width = pos(e) * 100 + "%"; });
  bar.addEventListener("pointerup", (e) => {
    if (dragging !== id) return;
    dragging = null;
    const d = getDur();
    if (d > 0) send(pos(e) * d);
  });
  bar.addEventListener("pointercancel", () => { dragging = null; });
}
bindSeek("m-prog", () => (ST && ST.music ? ST.music.dur : 0), (t) => api("music.seek", { value: t }));
bindSeek("video-prog", () => (ST && ST.video ? ST.video.dur : 0), (t) => api("video.seek", { value: t }));

/* ---------- library views ---------- */
function thumbButton(path, caption, cls) {
  const b = el("button", "thumb " + (cls || ""));
  b.dataset.path = path;
  let media;
  if (cls === "video") {
    media = el("video", "img");
    media.muted = true;
    media.preload = "metadata";
    media.playsInline = true;
    media.dataset.src = mediaURL(path) + "#t=2";
  } else {
    media = el("img", "img");
    media.loading = "lazy";
    media.decoding = "async";
    media.alt = "";
    media.src = thumbURL(path);
  }
  b.appendChild(media);
  if (caption) b.appendChild(el("span", "cap", esc(caption)));
  return b;
}

const lazyVideo = new IntersectionObserver((entries) => {
  entries.forEach((en) => {
    if (en.isIntersecting && en.target.dataset.src) {
      const v = en.target;
      v.src = v.dataset.src;
      delete v.dataset.src;
      lazyVideo.unobserve(v);
      v.addEventListener("loadedmetadata", () => {
        const p = v.play();
        if (p && p.then) p.then(() => setTimeout(() => v.pause(), 120)).catch(() => {});
      }, { once: true });
    }
  });
}, { rootMargin: "200px" });

function buildLibraryViews() {
  if (!LIB) return;
  const tabs = $("#deck-chips");
  tabs.innerHTML = "";
  if (!LIB.decks.find((d) => d.name === viewDeck)) viewDeck = null;
  if (!viewDeck && LIB.decks.length) viewDeck = S && S.lastDeck && LIB.decks.find((d) => d.name === S.lastDeck) ? S.lastDeck : LIB.decks[0].name;
  LIB.decks.forEach((d) => {
    const c = el("button", "", esc(d.name) + '<span class="count">' + d.slides.length + "</span>");
    c.dataset.deck = d.name;
    c.addEventListener("click", () => { viewDeck = d.name; buildSlideGrid(); render(); });
    tabs.appendChild(c);
  });
  tabs.classList.toggle("hidden", LIB.decks.length < 2);
  $("#slides-empty").classList.toggle("hidden", LIB.decks.length > 0);
  $("#slides-main").classList.toggle("hidden", LIB.decks.length === 0);
  buildSlideGrid();
  buildMediaGrid();
  buildPlaylistTabs();
  buildMusicList();
  buildPads();
}

function buildSlideGrid() {
  const grid = $("#slide-grid");
  grid.innerHTML = "";
  const d = LIB && LIB.decks.find((x) => x.name === viewDeck);
  if (!d) return;
  d.slides.forEach((p, i) => {
    const b = thumbButton(p, null, "slide");
    b.appendChild(el("span", "sn", String(i + 1)));
    b.dataset.index = i;
    b.setAttribute("aria-label", "Slide " + (i + 1));
    b.addEventListener("click", () => api("slide.open", { deck: d.name, index: i }));
    grid.appendChild(b);
  });
}

function buildMediaGrid() {
  const grid = $("#media-grid");
  grid.innerHTML = "";
  const list = LIB[mediaTab];
  const q = $("#media-search").value.trim().toLowerCase();
  let shown = 0;
  list.forEach((f) => {
    if (!matches(f.name, q)) return;
    shown++;
    const b = thumbButton(f.path, f.name, mediaTab === "videos" ? "video" : "");
    b.addEventListener("click", () => openSheet(f, mediaTab === "videos" ? "video" : "image"));
    grid.appendChild(b);
    const v = $("video", b);
    if (v) lazyVideo.observe(v);
  });
  $("#media-search").classList.toggle("hidden", list.length < 12);
  $("#media-none").classList.toggle("hidden", !(list.length && !shown));
  const empty = $("#media-empty");
  empty.classList.toggle("hidden", list.length > 0);
  empty.innerHTML = mediaTab === "videos"
    ? '<p class="empty-title">No videos yet</p><p>Put .mp4 or .webm files in <b>media/videos</b> on the laptop.</p>'
    : '<p class="empty-title">No pictures yet</p><p>Put .jpg or .png files in <b>media/images</b> on the laptop.</p>';
}
$$("#media-seg button").forEach((b) => b.addEventListener("click", () => {
  mediaTab = b.dataset.v;
  $$("#media-seg button").forEach((x) => x.classList.toggle("on", x === b));
  buildMediaGrid();
  render();
}));
$("#media-search").addEventListener("input", () => { buildMediaGrid(); render(); });

function playlistTracks(name) {
  if (!name) return LIB.music;
  const pl = (LIB.playlists || []).find((p) => p.name === name);
  if (!pl) return LIB.music;
  return pl.tracks.map((t) => LIB.music.find((m) => m.path === t)).filter(Boolean);
}

function buildPlaylistTabs() {
  const tabs = $("#pl-tabs");
  const lists = LIB.playlists || [];
  if (viewPlaylist === null || (viewPlaylist && !lists.find((p) => p.name === viewPlaylist))) {
    viewPlaylist = S && lists.find((p) => p.name === S.music.playlist) ? S.music.playlist : lists.length ? lists[0].name : "";
  }
  tabs.innerHTML = "";
  const add = (label, name, count) => {
    const b = el("button", "", esc(label) + '<span class="count">' + count + "</span>");
    b.dataset.pl = name;
    b.addEventListener("click", () => { viewPlaylist = name; buildMusicList(); render(); });
    tabs.appendChild(b);
  };
  lists.forEach((p) => add(p.name, p.name, p.tracks.length));
  add("All songs", "", LIB.music.length);
  tabs.classList.toggle("hidden", lists.length === 0);
  $("#pl-play").classList.toggle("hidden", lists.length === 0);
}

function buildMusicList() {
  const list = $("#m-list");
  list.innerHTML = "";
  const q = $("#m-search").value.trim().toLowerCase();
  const songs = playlistTracks(viewPlaylist);
  songs.forEach((f, i) => {
    const label = clean(viewPlaylist ? f.title || f.name : f.name);
    if (!matches(label, q) && !matches(f.name, q)) return;
    const b = el("button", "track", '<span class="n">' + (i + 1) + '</span><span class="t">' + esc(label) + '</span><span class="st">Playing</span>');
    b.dataset.path = f.path;
    b.addEventListener("click", () => api("music.play", { path: f.path, key: "playlist", str: viewPlaylist || "" }));
    list.appendChild(b);
  });
  $("#music-empty").classList.toggle("hidden", LIB.music.length > 0);
  $("#m-search").classList.toggle("hidden", songs.length < 8);
}
$("#pl-play").addEventListener("click", () => api("music.playlist", { str: viewPlaylist || "" }));
$("#m-search").addEventListener("input", () => { buildMusicList(); render(); });

function buildPads() {
  const pads = $("#pads");
  pads.innerHTML = "";
  const q = $("#snd-search").value.trim().toLowerCase();
  let shown = 0;
  LIB.sounds.forEach((f) => {
    if (!matches(f.name, q)) return;
    shown++;
    const b = el("button", "pad", "<span>" + esc(clean(f.name)) + "</span>");
    b.addEventListener("click", () => {
      api("sound.play", { path: f.path });
      b.classList.add("hit");
      setTimeout(() => b.classList.remove("hit"), 180);
    });
    pads.appendChild(b);
  });
  $("#sounds-empty").classList.toggle("hidden", LIB.sounds.length > 0);
  $("#snd-search").classList.toggle("hidden", LIB.sounds.length < 12);
  $("#snd-none").classList.toggle("hidden", !(LIB.sounds.length && !shown));
}
$("#snd-search").addEventListener("input", buildPads);

/* ---------- action sheet for pictures / videos ---------- */
function openSheet(f, kind) {
  $("#sheet-title").textContent = f.name;
  const img = $("#sheet-img");
  img.classList.toggle("hidden", kind !== "image");
  if (kind === "image") img.src = thumbURL(f.path);
  const acts = $("#sheet-actions");
  acts.innerHTML = "";
  const add = (label, fn, take) => {
    const b = el("button", "btn" + (take ? " take" : ""), esc(label));
    b.addEventListener("click", () => { fn(); closeSheet(); });
    acts.appendChild(b);
  };
  if (kind === "image") {
    add("Show on screen", () => api("main.show", { path: f.path }), true);
    add("Use as background", () => api("bg.set", { path: f.path }));
  } else {
    add("Play on screen", () => api("main.show", { path: f.path }), true);
    add("Play on screen, on repeat", () => api("main.show", { path: f.path, loop: true }));
    add("Play on screen, silent, on repeat", () => api("main.show", { path: f.path, loop: true, muted: true }));
    add("Use as background", () => api("bg.set", { path: f.path }));
  }
  $("#sheet").classList.remove("hidden");
}
function closeSheet() { $("#sheet").classList.add("hidden"); }
$("#sheet-cancel").addEventListener("click", closeSheet);
$("#sheet .sheet-back").addEventListener("click", closeSheet);

/* ---------- messages ---------- */
let textStyle = "center";
$$("#t-style button").forEach((b) => b.addEventListener("click", () => {
  textStyle = b.dataset.v;
  $$("#t-style button").forEach((x) => x.classList.toggle("on", x === b));
  if (S && S.text.visible) api("text.set", { message: S.text.message, style: textStyle });
}));
function recent() {
  try { return JSON.parse(localStorage.getItem("pc-recent") || "[]"); } catch (e) { return []; }
}
function renderRecent() {
  const box = $("#t-recent");
  box.innerHTML = "";
  recent().forEach((m) => {
    const c = el("button", "", esc(m));
    c.addEventListener("click", () => { $("#t-msg").value = m; api("text.set", { message: m, style: textStyle }); });
    box.appendChild(c);
  });
}
$("#t-show").addEventListener("click", () => {
  const m = $("#t-msg").value.trim();
  if (!m) return toast("Type a message first");
  api("text.set", { message: m, style: textStyle });
  localStorage.setItem("pc-recent", JSON.stringify([m].concat(recent().filter((x) => x !== m)).slice(0, 6)));
  renderRecent();
});
renderRecent();

/* ---------- render ---------- */
function setPlayIcon(btn, playing) {
  const html = playing ? ICON_PAUSE : ICON_PLAY;
  if (btn.dataset.icon !== html) { btn.innerHTML = html; btn.dataset.icon = html; }
}
function setImg(img, src) {
  if (img.dataset.src === src) return;
  img.dataset.src = src;
  if (src) img.src = src; else img.removeAttribute("src");
}

function render() {
  if (!S) return;
  const main = S.main, bg = S.bg;

  // header
  const offline = S.shows === 0;
  $("#top").classList.toggle("offline", offline);
  $("#tally-text").textContent = offline ? "Screen closed" : S.black ? "Black" : "Live";
  let nowTxt = describe(main) || (bg ? nameOf(bg.path) : "Nothing on screen");
  if (S.welcome) nowTxt = "QR welcome screen";
  $("#now-main").textContent = nowTxt;
  const sub = [];
  if (main && bg && !S.welcome) sub.push("Behind it: " + nameOf(bg.path));
  else if (!main && bg && !S.welcome) sub.push("Background");
  if (S.text.visible) sub.push("Message showing");
  $("#now-sub").textContent = sub.join(", ");
  $("#btn-black").classList.toggle("on", S.black);
  $("#btn-black").textContent = S.black ? "Bring back" : "Blackout";
  $("#slim").classList.toggle("offline", offline);
  $("#slim-tally").textContent = $("#tally-text").textContent;
  $("#slim-now").textContent = nowTxt;
  $("#slim-black").classList.toggle("on", S.black);
  $("#slim-black").textContent = $("#btn-black").textContent;

  // alerts
  const alerts = [];
  if (offline) alerts.push(["bad", 'The show screen isn\'t open on the laptop. <a href="#" data-act="show.open">Open it</a>']);
  if (ST && ST.blocked) alerts.push(["bad", "The laptop's browser blocked sound. Click the show screen once on the laptop."]);
  if (S.status && !dismissed.has(S.status)) alerts.push(["", esc(S.status), S.status]);
  const ah = alerts.map((a) => '<div class="alert ' + a[0] + '"><span class="alert-t">' + a[1] + "</span>"
    + (a[2] ? '<button class="alert-x" type="button" data-k="' + esc(a[2]) + '" aria-label="Close">Close</button>' : "") + "</div>").join("");
  if ($("#alerts").dataset.h !== ah) { $("#alerts").innerHTML = ah; $("#alerts").dataset.h = ah; }

  const notes = (LIB && LIB.notes) || [];
  const nh = notes.map((n) => "<li>" + esc(n) + "</li>").join("");
  if ($("#notes").dataset.h !== nh) { $("#notes").innerHTML = nh; $("#notes").dataset.h = nh; }
  $("#notes-wrap").classList.toggle("hidden", !notes.length);

  // screen tab
  $("#pv-main-name").textContent = describe(main) || "Nothing";
  $("#pv-bg-name").textContent = bg ? nameOf(bg.path) : "None";
  const isVideo = main && main.kind === "video";
  $("#video-card").classList.toggle("hidden", !isVideo);
  if (isVideo) {
    $("#video-name").textContent = nameOf(main.path);
    setPlayIcon($("#video-play"), S.videoPlaying);
    setPressed("video-loop", !!main.loop);
  }
  setSlider("video-vol", S.videoVolume, pct);
  setSlider("snd-vol", S.soundVolume, pct);
  setSwitch("t-welcome", S.welcome);
  setSwitch("set-duck", S.duck);
  setSlider("set-fade", S.fade, secs);
  setSlider("set-xf", S.crossfade, secs);
  setSlider("set-ducklvl", S.duckLevel, pct);
  $$("#set-after button").forEach((b) => b.classList.toggle("on", b.dataset.v === S.afterVideo));
  $("#devices").textContent = "Show screens open: " + S.shows + ". Phones connected: " + S.remotes + ".";

  if (LIB) {
    // slides
    const slidesOpen = $('[data-view="slides"]').classList.contains("on");
    if (main && main.kind === "slide" && viewDeck !== main.deck && !slidesOpen) {
      viewDeck = main.deck;
      buildSlideGrid();
    }
    $$("#deck-chips button").forEach((c) => c.classList.toggle("on", c.dataset.deck === viewDeck));
    const d = LIB.decks.find((x) => x.name === viewDeck);
    const onThis = main && main.kind === "slide" && main.deck === viewDeck;
    const idx = onThis ? main.index : S.lastDeck === viewDeck ? S.lastIndex : 0;
    if (d) {
      const curP = d.slides[idx];
      const nxtP = d.slides[idx + 1];
      setImg($("#slide-cur"), curP ? thumbURL(curP) : "");
      setImg($("#slide-nxt"), nxtP ? thumbURL(nxtP) : "");
      $("#nxt-cap").textContent = nxtP ? "Next" : "Last slide";
      $("#slide-count").textContent = idx + 1 + " / " + d.slides.length;
      $("#stage-cur").classList.toggle("live", !!onThis);
    }
    $$("#slide-grid .thumb").forEach((b) => b.classList.toggle("on", !!onThis && +b.dataset.index === main.index));

    // media badges
    $$("#media-grid .thumb").forEach((b) => {
      const p = b.dataset.path;
      const onMain = !!(main && main.path === p);
      const onBg = !!(bg && bg.path === p);
      b.classList.toggle("on", onMain);
      b.classList.toggle("bg", onBg && !onMain);
      $$(".tag", b).forEach((t) => t.remove());
      if (onMain) b.appendChild(el("span", "tag", "Live"));
      if (onBg) b.appendChild(el("span", "tag bgtag", "Background"));
    });
    const samePl = (S.music.playlist || "") === (viewPlaylist || "");
    $$("#m-list .track").forEach((b) => b.classList.toggle("on", samePl && b.dataset.path === S.music.track));
    $$("#pl-tabs button").forEach((b) => b.classList.toggle("on", b.dataset.pl === (viewPlaylist || "")));
    const plBtn = $("#pl-play");
    const isCur = samePl && S.music.playing;
    plBtn.classList.toggle("is-current", isCur);
    plBtn.textContent = isCur ? "Playing this playlist. Tap to start it over" : "Play " + (viewPlaylist ? viewPlaylist : "all songs");
  }

  // music
  const m = S.music;
  const title = m.track ? nameOf(m.track) : "Nothing playing";
  $("#m-title").textContent = title;
  $("#mini-title").textContent = m.track ? title : "No music playing";
  const plName = m.playlist ? m.playlist + " playlist. " : "";
  $("#m-next").textContent = !m.track ? "Pick a playlist or a song below"
    : m.repeat === "one" ? plName + "Repeating this song"
    : plName + (m.next ? "Up next: " + nameOf(m.next) : "Last song in the list");
  setPlayIcon($("#m-play"), m.playing);
  setPlayIcon($("#mini-play"), m.playing);
  setPressed("m-shuffle", m.shuffle);
  const rmode = m.repeat || "off";
  setPressed("m-repeat", rmode !== "off");
  $("#m-repeat").classList.toggle("is-one", rmode === "one");
  $("#m-repeat").setAttribute("aria-label", rmode === "one" ? "Repeat one song" : rmode === "all" ? "Repeat all" : "Repeat off");
  $("#m-shuffle").setAttribute("aria-label", m.shuffle ? "Shuffle on" : "Shuffle off");
  setSlider("m-vol", m.volume, pct);

  // text
  if (!$("#t-msg").value && S.text.message) $("#t-msg").value = S.text.message;
  if (S.text.style && S.text.visible) {
    textStyle = S.text.style;
    $$("#t-style button").forEach((x) => x.classList.toggle("on", x.dataset.v === textStyle));
  }

  renderProgress();
}

function renderProgress() {
  if (!S || !ST) return;
  const m = ST.music;
  if (m) {
    const p = m.dur ? (m.pos / m.dur) * 100 : 0;
    $("#mini-bar").style.width = (S.music.track ? p : 0) + "%";
    if (dragging !== "m-prog") {
      $("#m-pos").textContent = fmt(m.pos);
      $("#m-dur").textContent = fmt(m.dur);
      $("#m-prog .bar").style.width = p + "%";
    }
  }
  const v = ST.video;
  if (v && dragging !== "video-prog") {
    $("#video-pos").textContent = fmt(v.pos);
    $("#video-dur").textContent = fmt(v.dur);
    $("#video-prog .bar").style.width = (v.dur ? (v.pos / v.dur) * 100 : 0) + "%";
  }
}

document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible" && code && (!es || es.readyState === 2)) connect();
});

start();
