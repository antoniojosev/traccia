/**
 * Traccia tracking script. Works as a plain <script> tag (reads its own
 * config from data-* attributes) and as the entry point of the npm package
 * — same file, two distribution paths, zero build step either way.
 *
 * <script src="https://your-traccia.com/t.js" data-project="<project_id>" defer></script>
 *
 * Optional attributes:
 *   data-host    — ingest origin; defaults to the script's own origin, which
 *                  is the common case when Traccia is self-hosted on the same
 *                  domain as its tracking script. Set it when you vendor this
 *                  file into your own /public to dodge a cold-starting host.
 *   data-cookieless — "true" to never set a cookie. Visitors are then told
 *                  apart only within one day. Browsers sending Global Privacy
 *                  Control or Do Not Track always get this treatment.
 *   data-errors  — "true" to also report uncaught exceptions and unhandled
 *                  promise rejections as `error` events (capped per page load).
 *
 * Leaving yourself out of the numbers: open any page of the site once with
 * ?traccia=off (and ?traccia=on to undo it). It is remembered per browser.
 */
(function (window, document) {
  "use strict";

  var COOKIE_NAME = "_traccia_vid";
  var COOKIE_MAX_AGE = 60 * 60 * 24 * 395; // 13 months
  var OFF_KEY = "traccia_off";
  var MAX_AUTO_ERRORS_PER_LOAD = 10;

  // document.currentScript is only set while this file is being evaluated.
  // Read it now, synchronously — if we waited for DOMContentLoaded (which
  // init() may do) it would already be null and tracking would silently
  // stay off for any tag loaded without `defer` or with `async`.
  var scriptConfig = currentScriptConfig();

  // Same moment for the same reason: a router may rewrite the URL, dropping
  // the campaign tags, before init() runs.
  var landing = {
    choice: new URLSearchParams(window.location.search).get("traccia"),
    referrer: hostOf(document.referrer) === window.location.host ? "" : document.referrer,
    utm: readCampaign(),
  };

  function currentScriptConfig() {
    var script = document.currentScript;
    if (!script) return null;
    return {
      projectId: script.getAttribute("data-project"),
      host: script.getAttribute("data-host") || new URL(script.src).origin,
      cookieless: script.getAttribute("data-cookieless") === "true",
      captureErrors: script.getAttribute("data-errors") === "true",
    };
  }

  function generateId() {
    if (window.crypto && window.crypto.randomUUID) {
      return window.crypto.randomUUID();
    }
    // Fallback for older browsers without crypto.randomUUID — not
    // cryptographically strong, but a visitor_id only needs to be unique,
    // not unguessable.
    return "xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx".replace(/[xy]/g, function (c) {
      var r = (Math.random() * 16) | 0;
      var v = c === "x" ? r : (r & 0x3) | 0x8;
      return v.toString(16);
    });
  }

  function readCookie(name) {
    var match = document.cookie.match(new RegExp("(?:^|; )" + name + "=([^;]*)"));
    return match ? decodeURIComponent(match[1]) : null;
  }

  function writeCookie(name, value, maxAgeSeconds) {
    document.cookie =
      name + "=" + encodeURIComponent(value) + "; path=/; max-age=" + maxAgeSeconds + "; SameSite=Lax";
  }

  function asksForPrivacy() {
    return navigator.globalPrivacyControl === true || navigator.doNotTrack === "1";
  }

  // Storage access throws when the browser blocks it; that must never break
  // the page being measured.
  function isOptedOut() {
    try {
      return window.localStorage.getItem(OFF_KEY) === "1";
    } catch (e) {
      return false;
    }
  }

  function applyOptOutLink() {
    var choice = landing.choice;
    if (choice !== "off" && choice !== "on") return;
    var message;
    try {
      if (choice === "off") window.localStorage.setItem(OFF_KEY, "1");
      else window.localStorage.removeItem(OFF_KEY);
      message =
        choice === "off"
          ? "Traccia: visits from this browser are no longer counted on " + window.location.host
          : "Traccia: visits from this browser are counted again on " + window.location.host;
    } catch (e) {
      message = "Traccia: this browser blocks storage, so the choice can't be remembered";
    }
    window.alert(message);
  }

  function hostOf(url) {
    try {
      return new URL(url).host;
    } catch (e) {
      return "";
    }
  }

  function readCampaign() {
    var params = new URLSearchParams(window.location.search);
    var utm = {
      source: params.get("utm_source") || params.get("ref") || "",
      medium: params.get("utm_medium") || "",
      campaign: params.get("utm_campaign") || "",
    };
    return utm.source || utm.campaign ? utm : undefined;
  }

  function getOrCreateVisitorId() {
    var id = readCookie(COOKIE_NAME);
    if (!id) {
      id = generateId();
      writeCookie(COOKIE_NAME, id, COOKIE_MAX_AGE);
    }
    return id;
  }

  function Traccia(config) {
    this.projectId = config.projectId;
    this.host = config.host.replace(/\/$/, "");
    this.disabled = isOptedOut();
    // Without an ID the server derives one that expires at the end of the day.
    this.cookieless = config.cookieless || asksForPrivacy();
    if (this.cookieless) writeCookie(COOKIE_NAME, "", 0);
    this.visitorId = this.disabled || this.cookieless ? "" : getOrCreateVisitorId();
    this._lastPath = null;
    this._autoErrorsSent = 0;
  }

  Traccia.prototype._send = function (path, body) {
    if (this.disabled) return;
    var url = this.host + path;
    var payload = JSON.stringify(body);
    // keepalive lets the request survive a page unload — the same problem
    // navigator.sendBeacon solves. No Content-Type on purpose: a plain-text
    // body is a "simple" request, so browsers skip the CORS preflight that
    // would double the traffic and often gets lost on unload.
    if (window.fetch) {
      fetch(url, {
        method: "POST",
        body: payload,
        keepalive: true,
      }).catch(function () {});
    } else if (navigator.sendBeacon) {
      navigator.sendBeacon(url, payload);
    }
  };

  // arrival carries what is only true of the page that opened the visit:
  // where it came from and the campaign tags of its URL.
  Traccia.prototype._event = function (type, name, metadata, arrival) {
    this._send("/api/v1/track", {
      project_id: this.projectId,
      visitor_id: this.visitorId,
      type: type,
      name: name || "",
      path: window.location.pathname,
      referrer: (arrival && arrival.referrer) || "",
      utm: arrival && arrival.utm,
      automated: navigator.webdriver === true,
      metadata: metadata || {},
    });
  };

  Traccia.prototype.track = function (name, metadata) {
    this._event(name ? "custom" : "pageview", name, metadata);
  };

  Traccia.prototype.trackError = function (name, metadata) {
    this._event("error", name, metadata);
  };

  Traccia.prototype.identify = function (properties, name) {
    // Traits need a lasting ID to hang from, which is what was declined.
    if (this.cookieless) return;
    this._send("/api/v1/identify", {
      project_id: this.projectId,
      visitor_id: this.visitorId,
      name: name || "",
      properties: properties || {},
    });
  };

  // One pageview per distinct path. SPA routers (vue-router, Next.js App
  // Router, React Router) call history.replaceState on boot and before
  // nearly every navigation to stash scroll/state — without this guard each
  // of those would count as another visit to the same page.
  Traccia.prototype._trackPageview = function () {
    var path = window.location.pathname;
    if (path === this._lastPath) return;
    var arrival = this._lastPath === null ? landing : undefined;
    this._lastPath = path;
    this._event("pageview", "", null, arrival);
  };

  Traccia.prototype._bindAutoEvents = function () {
    var self = this;
    document.addEventListener("click", function (evt) {
      var el = evt.target.closest && evt.target.closest("[data-traccia-event]");
      if (el) self.track(el.getAttribute("data-traccia-event"));
    });
  };

  Traccia.prototype._trackSpaNavigation = function () {
    var self = this;
    var wrap = function (fn) {
      return function () {
        var result = fn.apply(this, arguments);
        self._trackPageview();
        return result;
      };
    };
    history.pushState = wrap(history.pushState);
    history.replaceState = wrap(history.replaceState);
    window.addEventListener("popstate", function () {
      self._trackPageview();
    });
  };

  Traccia.prototype._captureErrors = function () {
    var self = this;
    var report = function (name, metadata) {
      if (self._autoErrorsSent >= MAX_AUTO_ERRORS_PER_LOAD) return;
      self._autoErrorsSent++;
      self.trackError(name, metadata);
    };
    var describe = function (err) {
      if (!err) return {};
      if (typeof err !== "object") return { message: String(err).slice(0, 500) };
      return {
        message: String(err.message || "").slice(0, 500),
        // Stack traces are the one thing worth paying bytes for — cap them
        // so a pathological one can't blow past the request size.
        stack: String(err.stack || "").slice(0, 2000),
      };
    };
    window.addEventListener("error", function (evt) {
      // Resource load failures (img/script 404s) also fire "error" on
      // window, with no .message — skip them, they're not JS exceptions.
      if (!evt.message && !evt.error) return;
      var meta = describe(evt.error);
      if (!meta.message) meta.message = String(evt.message || "").slice(0, 500);
      if (evt.filename) meta.source = String(evt.filename).slice(0, 300);
      if (evt.lineno) meta.line = evt.lineno;
      if (evt.colno) meta.column = evt.colno;
      var name = (evt.error && evt.error.name) || "Error";
      report(name, meta);
    });
    window.addEventListener("unhandledrejection", function (evt) {
      var reason = evt.reason;
      var meta = describe(reason);
      var name = (reason && typeof reason === "object" && reason.name) || "UnhandledRejection";
      report(name, meta);
    });
  };

  function init() {
    var config = scriptConfig;
    if (!config || !config.projectId) {
      console.warn("traccia: missing data-project attribute, tracking disabled");
      return;
    }

    applyOptOutLink();
    var instance = new Traccia(config);
    instance._bindAutoEvents();
    instance._trackSpaNavigation();
    if (config.captureErrors) instance._captureErrors();
    instance._trackPageview();
    window.traccia = instance;
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})(window, document);
