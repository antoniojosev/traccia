"use strict";
// Runs the real file against a minimal fake browser: no dependencies, no build.
const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../src/traccia.js"), "utf8");

function visit({ url = "https://a.com/", referrer = "", cookie = "", storage = {}, navigator = {}, attrs = {}, storageBlocked = false, readyState = "complete" } = {}) {
  const sent = [];
  const alerts = [];
  const cookies = [];
  const listeners = {};
  const location = new URL(url);
  const move = (_s, _t, to) => { if (to) location.href = new URL(to, location.href).href; };
  const attributes = { "data-project": "p", ...attrs };
  const document = {
    readyState,
    referrer,
    currentScript: { src: "https://t.example/t.js", getAttribute: (n) => attributes[n] ?? null },
    addEventListener: (type, fn) => { listeners[type] = fn; },
    get cookie() { return cookie; },
    set cookie(v) { cookies.push(v); },
  };
  const window = {
    location,
    crypto: { randomUUID: () => "11111111-1111-4111-8111-111111111111" },
    alert: (m) => alerts.push(m),
    addEventListener: (type, fn) => { listeners[type] = fn; },
    fetch: true,
    get localStorage() {
      if (storageBlocked) throw new Error("SecurityError");
      return {
        getItem: (k) => storage[k] ?? null,
        setItem: (k, v) => { storage[k] = v; },
        removeItem: (k) => { delete storage[k]; },
      };
    },
  };
  const history = { pushState: move, replaceState: move };
  vm.runInNewContext(source, {
    window, document, history, navigator, console, URL, URLSearchParams,
    fetch: (to, init) => { sent.push({ to, init, body: JSON.parse(init.body) }); return Promise.resolve(); },
  });
  return { sent, alerts, cookies, storage, history, listeners, traccia: window.traccia };
}

test("sends one pageview per path, without triggering a CORS preflight", () => {
  const { sent, history } = visit();
  history.replaceState(null, "", "/");
  history.pushState(null, "", "/dos");
  assert.deepEqual(sent.map((s) => s.body.path), ["/", "/dos"]);
  assert.equal(sent[0].to, "https://t.example/api/v1/track");
  assert.equal(sent[0].init.headers, undefined);
  assert.equal(sent[0].init.keepalive, true);
});

test("referrer and campaign belong to the first pageview only", () => {
  const { sent, history, traccia } = visit({
    url: "https://a.com/?utm_source=instagram&utm_medium=social&utm_campaign=ep01",
    referrer: "https://l.instagram.com/",
  });
  history.pushState(null, "", "/dos");
  traccia.track("compra", { total: 3 });
  assert.equal(sent[0].body.referrer, "https://l.instagram.com/");
  assert.deepEqual({ ...sent[0].body.utm }, { source: "instagram", medium: "social", campaign: "ep01" });
  for (const later of sent.slice(1)) {
    assert.equal(later.body.referrer, "");
    assert.equal(later.body.utm, undefined);
  }
  assert.equal(sent[2].body.type, "custom");
  assert.equal(sent[2].body.metadata.total, 3);
});

test("ignores the site's own pages as referrer and accepts ?ref=", () => {
  const { sent } = visit({ url: "https://a.com/x?ref=producthunt", referrer: "https://a.com/" });
  assert.equal(sent[0].body.referrer, "");
  assert.equal(sent[0].body.utm.source, "producthunt");
});

test("?traccia=off silences the browser, ?traccia=on brings it back", () => {
  const storage = {};
  const off = visit({ url: "https://a.com/?traccia=off", storage });
  off.traccia.track("algo");
  off.traccia.trackError("algo");
  assert.equal(off.sent.length, 0);
  assert.equal(off.alerts.length, 1);
  assert.equal(off.cookies.length, 0);
  assert.equal(visit({ storage }).sent.length, 0);
  assert.equal(visit({ url: "https://a.com/?traccia=on", storage }).sent.length, 1);
  assert.equal(visit({ storage }).sent.length, 1);
});

test("privacy signals and data-cookieless mean no cookie, no ID and no traits", () => {
  for (const opts of [
    { navigator: { globalPrivacyControl: true } },
    { navigator: { doNotTrack: "1" } },
    { attrs: { "data-cookieless": "true" } },
  ]) {
    const { sent, cookies, traccia } = visit(opts);
    traccia.identify({ plan: "pro" }, "ana");
    assert.equal(sent.length, 1);
    assert.equal(sent[0].body.visitor_id, "");
    assert.ok(cookies.every((c) => c.includes("max-age=0")), "only expires old cookies");
  }
});

test("reuses the visitor cookie and reports automation", () => {
  const { sent, cookies } = visit({ cookie: "x=1; _traccia_vid=abc", navigator: { webdriver: true } });
  assert.equal(sent[0].body.visitor_id, "abc");
  assert.equal(sent[0].body.automated, true);
  assert.equal(cookies.length, 0);
});

test("keeps working when the browser blocks storage", () => {
  assert.equal(visit({ storageBlocked: true }).sent.length, 1);
  assert.equal(visit({ storageBlocked: true, url: "https://a.com/?traccia=off" }).alerts.length, 1);
});

test("captures errors only when asked, at most 10 per load", () => {
  assert.equal(visit().listeners.error, undefined);
  const { sent, listeners } = visit({ attrs: { "data-errors": "true" } });
  for (let i = 0; i < 15; i++) listeners.error({ message: "boom", error: new TypeError("boom") });
  const errors = sent.filter((s) => s.body.type === "error");
  assert.equal(errors.length, 10);
  assert.equal(errors[0].body.name, "TypeError");
});

test("stays off without a project", () => {
  const { sent, traccia } = visit({ attrs: { "data-project": "" } });
  assert.equal(sent.length, 0);
  assert.equal(traccia, undefined);
});

test("keeps the campaign when a router rewrites the URL before the page loads", () => {
  const { sent, history, listeners } = visit({ url: "https://a.com/?utm_source=tiktok", readyState: "loading" });
  assert.equal(sent.length, 0);
  history.replaceState(null, "", "/es");
  listeners.DOMContentLoaded();
  assert.equal(sent.length, 1);
  assert.equal(sent[0].body.path, "/es");
  assert.equal(sent[0].body.utm.source, "tiktok");
});
