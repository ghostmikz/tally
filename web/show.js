"use strict";
const $ = (s) => document.querySelector(s);
const mediaURL = (p) => "/media/" + p.split("/").map(encodeURIComponent).join("/");
let S = null;
let library = null;
let blocked = false;
const params = new URLSearchParams(location.search);
const MIRROR = params.has("mirror");
const CODE = params.get("code") || "";
const q = (u) => u + (u.includes("?") ? "&" : "?") + "code=" + encodeURIComponent(CODE);
if (MIRROR) document.documentElement.classList.add("mirror");
let myId = 0;
let resume = null;
const isPrimary = () => !MIRROR && !!S && myId !== 0 && S.primary === myId;
const silent = () => !isPrimary();
function resumeAt(pos, at) {
  const late = at ? Math.max(0, (Date.now() - at) / 1000) : 0;
  return Math.max(0, (pos || 0) + Math.min(late, 30));
}

function post(url, body) {
  if (MIRROR) return Promise.resolve();
  return fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }).catch(() => {});
}
const cmd = (action, extra) => post("/api/cmd", Object.assign({ action }, extra || {}));
const report = (body) => (isPrimary() ? post("/api/report", body) : Promise.resolve());

function tryPlay(el) {
  if (MIRROR) return;
  const p = el.play();
  if (p && p.catch) {
    p.catch((e) => {
      if (e && e.name === "NotAllowedError") {
        blocked = true;
        $("#notice").classList.add("on");
      }
    });
  }
}

document.addEventListener("click", () => {
  if (!blocked) return;
  blocked = false;
  $("#notice").classList.remove("on");
  document.querySelectorAll("video, audio").forEach((el) => {
    if (el.dataset.wantPlay === "1") tryPlay(el);
  });
  music.decks.forEach((a) => { if (a.dataset.wantPlay === "1") tryPlay(a); });
});

/* ---------- visual layers (background + main) ---------- */
class Layer {
  constructor(el, isMain) {
    this.el = el;
    this.isMain = isMain;
    this.seq = 0;
    this.pane = null;
  }
  fadeMs() { return Math.round((S ? S.fade : 0.6) * 1000); }
  clear() {
    if (!this.pane) return;
    const old = this.pane;
    this.pane = null;
    this.seq = 0;
    this.retire(old);
  }
  retire(old) {
    old.style.transitionDuration = this.fadeMs() + "ms";
    old.classList.remove("in");
    const v = old.querySelector("video");
    setTimeout(() => {
      if (v) { v.pause(); v.removeAttribute("src"); v.load(); }
      old.remove();
    }, this.fadeMs() + 80);
    if (v && this.isMain) fadeOutVideo(v, this.fadeMs());
  }
  set(item) {
    if (!item) return this.clear();
    if (item.seq === this.seq) return this.update(item);
    this.seq = item.seq;
    const pane = document.createElement("div");
    pane.className = "pane" + (item.kind === "slide" ? " slide" : "");
    pane.style.transitionDuration = this.fadeMs() + "ms";
    let el;
    const isVideo = item.kind === "video";
    if (isVideo) {
      el = document.createElement("video");
      el.playsInline = true;
      el.preload = "auto";
      el.loop = !!item.loop;
      el.muted = !this.isMain || !!item.muted || silent();
      el.volume = this.isMain ? videoVolume() : 0;
      el.src = mediaURL(item.path) + (MIRROR ? "#t=2" : "");
      el.addEventListener("error", () => {
        if (this.pane === pane && el.getAttribute("src")) report({ event: "mediaError", path: item.path, where: this.isMain ? "main" : "bg", seq: item.seq });
      });
      if (MIRROR) {
        el.muted = true;
        el.preload = "metadata";
        el.addEventListener("loadedmetadata", () => {
          const p = el.play();
          if (p && p.then) p.then(() => setTimeout(() => el.pause(), 120)).catch(() => {});
        }, { once: true });
      }
      el.dataset.wantPlay = "1";
      if (this.isMain) {
        const seq = item.seq;
        el.addEventListener("ended", () => report({ event: "videoEnded", seq }));
        if (resume && resume.videoSeq === seq && resume.videoPos > 1) {
          const r = resume;
          el.addEventListener("loadedmetadata", () => {
            const t = resumeAt(r.videoPos, r.at);
            if (!isFinite(el.duration) || t < el.duration - 1) el.currentTime = t;
          }, { once: true });
        }
      }
    } else {
      el = document.createElement("img");
      el.decoding = "async";
      el.addEventListener("error", () => {
        if (this.pane === pane) report({ event: "mediaError", path: item.path, where: this.isMain ? "main" : "bg", seq: item.seq });
      });
      el.src = mediaURL(item.path);
    }
    pane.appendChild(el);
    this.el.appendChild(pane);
    const old = this.pane;
    this.pane = pane;
    const reveal = () => {
      if (this.pane !== pane) return;
      void pane.offsetWidth;
      pane.classList.add("in");
      if (old) this.retire(old);
    };
    if (isVideo) {
      let shown = false;
      const go = () => { if (!shown) { shown = true; reveal(); } };
      el.addEventListener("loadeddata", go, { once: true });
      el.addEventListener("error", go, { once: true });
      setTimeout(go, 1500);
      if (!this.isMain || S.videoPlaying) tryPlay(el);
    } else {
      let shown = false;
      const go = () => { if (!shown) { shown = true; reveal(); } };
      (el.decode ? el.decode() : Promise.resolve()).then(go, go);
      setTimeout(go, 1500);
    }
    if (item.kind === "slide") preloadAround(item);
  }
  update(item) {
    const v = this.pane && this.pane.querySelector("video");
    if (!v) return;
    v.loop = !!item.loop;
    if (this.isMain) {
      v.muted = !!item.muted || silent();
      v.volume = videoVolume();
      if (S.videoPlaying && v.paused) { v.dataset.wantPlay = "1"; tryPlay(v); }
      if (!S.videoPlaying && !v.paused) { v.dataset.wantPlay = "0"; v.pause(); }
    }
  }
  video() { return this.pane && this.pane.querySelector("video"); }
}

function fadeOutVideo(v, ms) {
  const start = v.volume, t0 = performance.now();
  const step = () => {
    const k = Math.min(1, (performance.now() - t0) / Math.max(1, ms));
    v.volume = Math.max(0, start * (1 - k));
    if (k < 1) setTimeout(step, 30);
  };
  step();
}

const preloaded = new Map();
function preloadAround(item) {
  if (!library) return;
  const deck = library.decks.find((d) => d.name === item.deck);
  if (!deck) return;
  for (const i of [item.index + 1, item.index + 2, item.index - 1]) {
    const p = deck.slides[i];
    if (p && !preloaded.has(p)) {
      const im = new Image();
      im.src = mediaURL(p);
      preloaded.set(p, im);
      if (preloaded.size > 30) preloaded.delete(preloaded.keys().next().value);
    }
  }
}

const bgLayer = new Layer($("#bg"), false);
const mainLayer = new Layer($("#main"), true);

function videoVolume() { return S ? S.videoVolume / 100 : 1; }

/* ---------- music with crossfade ---------- */
const music = {
  decks: [new Audio(), new Audio()],
  active: 0,
  seq: 0,
  ended: new Set(),
};
music.decks.forEach((a, i) => {
  a.preload = "auto";
  a.gain = 0;
  a.target = 0;
  a.rate = 1;
  a.addEventListener("timeupdate", () => checkEnd(a));
  a.addEventListener("ended", () => endTrack(a));
  a.addEventListener("error", () => {
    if (a.mseq !== music.seq || !a.getAttribute("src")) return;
    report({ event: "mediaError", path: a.mpath, where: "music", seq: a.mseq });
    setTimeout(() => endTrack(a), 800);
  });
});

function musicLevel() {
  if (!S) return 0;
  let v = S.music.volume / 100;
  const m = S.main;
  if (S.duck && m && m.kind === "video" && S.videoPlaying && !m.muted) v *= S.duckLevel / 100;
  return v;
}

function endTrack(a) {
  if (!a.mseq || music.ended.has(a.mseq) || a.mseq !== music.seq) return;
  music.ended.add(a.mseq);
  report({ event: "musicEnded", seq: a.mseq });
}

function checkEnd(a) {
  if (!S || a.mseq !== music.seq || !isFinite(a.duration)) return;
  const xf = S.crossfade;
  if (xf > 0 && S.music.next && a.duration > xf * 3 && a.duration - a.currentTime <= xf) endTrack(a);
}

function setMusic(m) {
  if (silent()) {
    music.decks.forEach((a) => { a.target = 0; a.gain = 0; a.dataset.wantPlay = "0"; if (!a.paused) a.pause(); });
    music.seq = 0;
    return;
  }
  const cur = music.decks[music.active];
  if (m.track && m.seq !== music.seq) {
    music.seq = m.seq;
    const xf = Math.max(0.05, S.crossfade);
    cur.target = 0;
    cur.rate = 1 / xf;
    cur.dataset.wantPlay = "0";
    music.active = 1 - music.active;
    const nx = music.decks[music.active];
    nx.src = mediaURL(m.track);
    nx.mseq = m.seq;
    nx.mpath = m.track;
    nx.gain = cur.gain > 0.01 && S.crossfade > 0 ? 0 : (m.playing ? 1 : 0);
    nx.target = m.playing ? 1 : 0;
    nx.rate = 1 / xf;
    nx.volume = nx.gain * musicLevel();
    if (resume && resume.musicSeq === m.seq && resume.musicPos > 1) {
      const r = resume;
      nx.gain = m.playing ? 1 : 0;
      nx.addEventListener("loadedmetadata", () => {
        const t = resumeAt(r.musicPos, r.at);
        if (!isFinite(nx.duration) || t < nx.duration - 1) nx.currentTime = t;
      }, { once: true });
    }
    if (m.playing) { nx.dataset.wantPlay = "1"; tryPlay(nx); }
    return;
  }
  if (!m.track) {
    music.decks.forEach((a) => { a.target = 0; a.rate = 3; a.dataset.wantPlay = "0"; });
    return;
  }
  if (m.playing) {
    if (cur.target !== 1 || cur.paused) {
      cur.target = 1;
      cur.rate = 2;
      cur.dataset.wantPlay = "1";
      if (cur.paused) tryPlay(cur);
    }
  } else {
    music.decks.forEach((a) => { a.target = 0; a.rate = 2; a.dataset.wantPlay = "0"; });
  }
}

let lastTick = performance.now();
let smoothLevel = null;
setInterval(() => {
  const now = performance.now();
  const dt = Math.min(0.25, (now - lastTick) / 1000);
  lastTick = now;
  const target = musicLevel();
  if (smoothLevel === null) smoothLevel = target;
  if (target < smoothLevel) smoothLevel = Math.max(target, smoothLevel - 1.2 * dt);
  else smoothLevel = Math.min(target, smoothLevel + 0.5 * dt);
  const lvl = smoothLevel;
  music.decks.forEach((a) => {
    if (a.gain !== a.target) {
      const d = a.rate * dt;
      a.gain = a.gain < a.target ? Math.min(a.target, a.gain + d) : Math.max(a.target, a.gain - d);
    }
    const want = Math.max(0, Math.min(1, a.gain * lvl));
    if (Math.abs(a.volume - want) > 0.001) a.volume = want;
    if (a.gain === 0 && a.target === 0 && !a.paused) a.pause();
  });
  const mv = mainLayer.video();
  if (mv && S && !mv.muted) {
    const vw = videoVolume();
    if (Math.abs(mv.volume - vw) > 0.01 && mainLayer.pane && mainLayer.pane.classList.contains("in")) mv.volume = vw;
  }
}, 40);

/* ---------- sounds ---------- */
const sounds = new Set();
function playSound(path) {
  if (silent()) return;
  const a = new Audio(mediaURL(path));
  a.volume = S ? Math.max(0, Math.min(1, S.soundVolume / 100)) : 0.8;
  sounds.add(a);
  a.addEventListener("ended", () => sounds.delete(a));
  tryPlay(a);
}

/* ---------- text ---------- */
let textSeq = -1;
function setText(t) {
  const center = $("#text .center"), lower = $("#text .lower"), ticker = $("#text .ticker");
  const on = t.visible && t.message;
  if (t.seq !== textSeq && on) {
    textSeq = t.seq;
    center.querySelector("p").textContent = t.message;
    lower.textContent = t.message;
    const span = ticker.querySelector("span");
    span.textContent = t.message;
    span.style.animation = "none";
    void span.offsetWidth;
    span.style.animation = "";
    setTimeout(() => {
      const w = span.scrollWidth;
      span.style.animationDuration = Math.max(8, w / 220) + "s";
    });
    if (t.style === "center") setTimeout(() => fitText(center.querySelector("p"), center), 0);
    if (t.style === "lower") setTimeout(() => fitLower(lower), 0);
  }
  center.classList.toggle("on", !!on && t.style === "center");
  lower.classList.toggle("on", !!on && t.style === "lower");
  ticker.classList.toggle("on", !!on && t.style === "ticker");
}

function fitText(p, box) {
  const vh = window.innerHeight / 100;
  let size = 16;
  p.style.fontSize = size * vh + "px";
  const maxH = box.clientHeight * 0.88, maxW = box.clientWidth * 0.86;
  while (size > 3 && (p.scrollHeight > maxH || p.scrollWidth > maxW)) {
    size -= 0.5;
    p.style.fontSize = size * vh + "px";
  }
}

function fitLower(box) {
  const vh = window.innerHeight / 100;
  let size = 4.6;
  box.style.fontSize = size * vh + "px";
  while (size > 2.4 && box.scrollHeight > box.clientHeight) {
    size -= 0.2;
    box.style.fontSize = size * vh + "px";
  }
}

/* ---------- apply state ---------- */
let mutedShown = false;
function apply() {
  if (silent() && sounds.size) { sounds.forEach((a) => a.pause()); sounds.clear(); }
  const second = !MIRROR && myId !== 0 && !isPrimary() && S.shows > 1;
  if (second && !mutedShown) {
    mutedShown = true;
    $("#muted").classList.add("on");
    setTimeout(() => $("#muted").classList.remove("on"), 8000);
  }
  if (!second) mutedShown = false;
  bgLayer.set(S.bg);
  mainLayer.set(S.main);
  setMusic(S.music);
  setText(S.text);
  $("#black").classList.toggle("on", S.black);
  $("#welcome").classList.toggle("on", S.welcome);
  $("#welcome").classList.toggle("connected", S.remotes > 0);
}

function onFx(f) {
  switch (f.kind) {
    case "sound": playSound(f.path); break;
    case "soundStop":
      sounds.forEach((a) => a.pause());
      sounds.clear();
      break;
    case "musicSeek": {
      const a = music.decks[music.active];
      if (isFinite(a.duration)) a.currentTime = Math.max(0, Math.min(a.duration - 0.5, f.t));
      break;
    }
    case "videoSeek": {
      const v = mainLayer.video();
      if (v) {
        v.currentTime = Math.max(0, f.t || 0);
        if (S.videoPlaying) tryPlay(v);
      }
      break;
    }
    case "reload": location.reload(); break;
    case "primary": if (f.id === myId) resume = f.resume; break;
  }
}

/* ---------- status back to the remote ---------- */
if (!MIRROR) setInterval(() => {
  if (!S || !isPrimary()) return;
  const a = music.decks[music.active];
  const v = mainLayer.video();
  report({
    status: {
      music: { seq: a.mseq || 0, pos: a.currentTime || 0, dur: isFinite(a.duration) ? a.duration : 0 },
      video: v ? { seq: mainLayer.seq, pos: v.currentTime || 0, dur: isFinite(v.duration) ? v.duration : 0, paused: v.paused } : null,
      blocked,
      at: Date.now(),
    },
  });
}, 700);

/* ---------- connection ---------- */
async function loadLibrary() {
  try {
    library = await (await fetch(q("/api/library"))).json();
    if (S && S.main && S.main.kind === "slide") preloadAround(S.main);
  } catch (e) {}
}

async function loadInfo() {
  try {
    const info = await (await fetch(q("/api/info"))).json();
    $("#w-code").textContent = info.code || "";
    const list = info.addrs || [];
    const box = $("#qrs");
    box.innerHTML = "";
    if (!list.length) {
      box.innerHTML = '<p class="no-net">This laptop isn\'t on a network yet. Connect it to Wi-Fi or your phone\'s hotspot, and the code shows up here by itself.</p>';
      $("#w-step2").textContent = "Scan the code.";
      return;
    }
    const size = list.length === 1 ? "46vh" : list.length === 2 ? "34vh" : "26vh";
    list.forEach((a, i) => {
      const f = document.createElement("figure");
      f.className = "qr-card";
      f.style.setProperty("--q", size);
      const img = document.createElement("img");
      img.alt = "";
      img.src = q("/qr.png?i=" + i + "&t=" + Date.now());
      const wrap = document.createElement("div");
      wrap.className = "qr";
      wrap.appendChild(img);
      const cap = document.createElement("figcaption");
      const b = document.createElement("b");
      b.textContent = a.label;
      const u = document.createElement("span");
      u.textContent = a.url.replace("http://", "");
      cap.append(b, u);
      f.append(wrap, cap);
      box.appendChild(f);
    });
    $("#w-step2").textContent = list.length === 1
      ? "Scan the code, or open " + list[0].url.replace("http://", "")
      : "Scan the code for the network your phone is on.";
  } catch (e) {}
}

function connect() {
  const es = new EventSource(q("/api/events?role=" + (MIRROR ? "mirror" : "show")));
  es.addEventListener("state", (e) => {
    S = JSON.parse(e.data);
    $("#offline").classList.remove("on");
    apply();
  });
  es.addEventListener("hello", (e) => {
    const h = JSON.parse(e.data);
    myId = h.id;
    resume = h.resume;
  });
  es.addEventListener("fx", (e) => onFx(JSON.parse(e.data)));
  es.addEventListener("library", loadLibrary);
  es.addEventListener("info", loadInfo);
  es.onerror = () => $("#offline").classList.add("on");
  es.onopen = () => { loadLibrary(); loadInfo(); };
}
connect();

/* ---------- keyboard on the laptop (backup if the phone dies) ---------- */
document.addEventListener("keydown", (e) => {
  if (MIRROR) return;
  const k = e.key;
  if (["ArrowRight", "PageDown", "ArrowDown"].includes(k)) cmd("slide.next");
  else if (["ArrowLeft", "PageUp", "ArrowUp"].includes(k)) cmd("slide.prev");
  else if (k === "b" || k === "B" || k === ".") cmd("black");
  else if (k === "m" || k === "M") cmd("music.toggle");
  else if (k === "n" || k === "N") cmd("music.next");
  else if (k === "c" || k === "C") cmd("main.clear");
  else if (k === "w" || k === "W") cmd("welcome");
  else if (k === " ") cmd("video.toggle");
  else if (k === "f" || k === "F") {
    if (document.fullscreenElement) document.exitFullscreen();
    else document.documentElement.requestFullscreen().catch(() => {});
  } else return;
  e.preventDefault();
});

let idleTimer;
document.addEventListener("mousemove", () => {
  document.body.classList.remove("idle");
  clearTimeout(idleTimer);
  idleTimer = setTimeout(() => document.body.classList.add("idle"), 2000);
});
document.body.classList.add("idle");
window.addEventListener("resize", () => {
  if (S && S.text.visible && S.text.style === "center") fitText($("#text .center p"), $("#text .center"));
  if (S && S.text.visible && S.text.style === "lower") fitLower($("#text .lower"));
});

/* keep the laptop screen from going to sleep */
let wakeLock = null;
async function keepAwake() {
  if (MIRROR || !("wakeLock" in navigator) || document.visibilityState !== "visible" || wakeLock) return;
  try {
    wakeLock = await navigator.wakeLock.request("screen");
    wakeLock.addEventListener("release", () => { wakeLock = null; });
  } catch (e) {}
}
document.addEventListener("visibilitychange", keepAwake);
document.addEventListener("click", keepAwake);
setInterval(keepAwake, 20000);
keepAwake();
