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

function post(url, body) {
  if (MIRROR) return Promise.resolve();
  return fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }).catch(() => {});
}
const cmd = (action, extra) => post("/api/cmd", Object.assign({ action }, extra || {}));
const report = (body) => post("/api/report", body);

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
      el.muted = !this.isMain || !!item.muted;
      el.volume = this.isMain ? videoVolume() : 0;
      el.src = mediaURL(item.path) + (MIRROR ? "#t=2" : "");
      if (MIRROR) { el.muted = true; el.preload = "metadata"; }
      el.dataset.wantPlay = "1";
      if (this.isMain) {
        const seq = item.seq;
        el.addEventListener("ended", () => report({ event: "videoEnded", seq }));
      }
    } else {
      el = document.createElement("img");
      el.decoding = "async";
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
      v.muted = !!item.muted;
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
  a.addEventListener("error", () => { if (a.mseq === music.seq) setTimeout(() => endTrack(a), 800); });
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
  if (MIRROR) return;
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
    nx.gain = cur.gain > 0.01 && S.crossfade > 0 ? 0 : (m.playing ? 1 : 0);
    nx.target = m.playing ? 1 : 0;
    nx.rate = 1 / xf;
    nx.volume = nx.gain * musicLevel();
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
  if (MIRROR) return;
  const a = new Audio(mediaURL(path));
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

/* ---------- countdown + clock ---------- */
let lastShownSec = null;
let doneSeq = -1;
function pad(n) { return String(n).padStart(2, "0"); }
function digits(txt) {
  return txt.split("").map((ch) => (ch === ":" ? '<span class="c">:</span>' : '<span class="d">' + ch + "</span>")).join("");
}
function newYearOf(target) {
  const d = new Date(target);
  return d.getMonth() === 0 && d.getDate() === 1 && d.getHours() === 0 && d.getMinutes() === 0 ? String(d.getFullYear()) : "";
}
function renderCountdown() {
  const box = $("#countdown");
  const c = S && S.countdown;
  if (!c || !c.visible || !c.target) {
    box.classList.remove("on");
    return;
  }
  box.classList.add("on");
  const left = c.target - Date.now();
  $("#cd-label").textContent = c.label || "";
  const timeEl = $("#cd-time");
  if (left <= 0) {
    if (doneSeq !== c.seq) {
      doneSeq = c.seq;
      const year = newYearOf(c.target);
      const end = $("#cd-end");
      $("#cd-end-text").textContent = c.endText || "";
      end.classList.toggle("big", !year);
      $("#cd-year").innerHTML = year
        .split("")
        .map((ch, i) => '<span style="animation-delay:' + (0.35 + i * 0.12) + 's">' + ch + "</span>")
        .join("");
      box.classList.add("done");
      box.classList.remove("final");
    }
    return;
  }
  if (box.classList.contains("done")) { box.classList.remove("done"); doneSeq = -1; }
  const secs = Math.ceil(left / 1000);
  const h = Math.floor(secs / 3600), m = Math.floor((secs % 3600) / 60), s = secs % 60;
  let txt;
  if (h > 0) txt = h + ":" + pad(m) + ":" + pad(s);
  else if (m > 0) txt = m + ":" + pad(s);
  else txt = String(s);
  const final = secs <= 10;
  box.classList.toggle("final", final);
  if (timeEl.dataset.t !== txt) {
    timeEl.dataset.t = txt;
    timeEl.innerHTML = digits(txt);
    if (final && lastShownSec !== secs) {
      timeEl.classList.remove("pop");
      void timeEl.offsetWidth;
      timeEl.classList.add("pop");
    }
    lastShownSec = secs;
  }
}

function renderClock() {
  const el = $("#clock");
  el.classList.toggle("on", !!(S && S.clock));
  const d = new Date();
  el.textContent = pad(d.getHours()) + ":" + pad(d.getMinutes());
}
setInterval(() => { renderCountdown(); renderClock(); }, 100);

/* ---------- apply state ---------- */
function apply() {
  bgLayer.set(S.bg);
  mainLayer.set(S.main);
  setMusic(S.music);
  setText(S.text);
  renderCountdown();
  $("#black").classList.toggle("on", S.black);
  $("#welcome").classList.toggle("on", S.welcome);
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
  }
}

/* ---------- status back to the remote ---------- */
if (!MIRROR) setInterval(() => {
  if (!S) return;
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
    $("#w-url").textContent = info.remote;
    $("#w-code").textContent = info.code || "";
    $("#qr").src = q("/qr.png?t=" + Date.now());
  } catch (e) {}
}

function connect() {
  const es = new EventSource(q("/api/events?role=" + (MIRROR ? "mirror" : "show")));
  es.addEventListener("state", (e) => {
    S = JSON.parse(e.data);
    $("#offline").classList.remove("on");
    apply();
  });
  es.addEventListener("fx", (e) => onFx(JSON.parse(e.data)));
  es.addEventListener("library", loadLibrary);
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
});
