/* Shared by the studio page and the client review page.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * comment or a title is whatever someone typed, and it goes into the page as
 * text. Pin positions are set through element.style, which a strict
 * style-src policy allows (a style attribute written into markup it would
 * silently drop). */
var Proof = (function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }

  function api(method, path, body, isForm) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      if (isForm) {
        options.body = body;
      } else {
        options.headers["Content-Type"] = "application/json";
        options.body = JSON.stringify(body);
      }
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) {
          var err = new Error((payload && payload.error) || ("the tool returned " + response.status));
          err.status = response.status;
          throw err;
        }
        return payload;
      });
    });
  }

  // A time in the viewer's own clock, with the zone named, so nobody reads it as another zone.
  function when(iso) {
    var d = new Date(iso);
    if (isNaN(d.getTime())) return String(iso);
    return d.toLocaleString(undefined, { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", timeZoneName: "short" });
  }

  function size(bytes) {
    if (bytes >= 1048576) return (bytes / 1048576).toFixed(1) + " MiB";
    if (bytes >= 1024) return Math.round(bytes / 1024) + " KiB";
    return bytes + " bytes";
  }

  function short(sha) { return sha ? sha.slice(0, 12) : ""; }

  function clock(ms) {
    var s = Math.floor(ms / 1000), m = Math.floor(s / 60);
    var rest = String(s % 60); if (rest.length < 2) rest = "0" + rest;
    var tenths = Math.floor((ms % 1000) / 100);
    return m + ":" + rest + "." + tenths;
  }

  // Where a comment is pinned, in words, for the list and for print.
  function pinText(pin) {
    var parts = [];
    if (pin && pin.page) parts.push("page " + pin.page);
    if (pin && pin.atMs !== undefined && pin.atMs !== null) parts.push("at " + clock(pin.atMs));
    if (pin && pin.point) parts.push("pinned " + Math.round(pin.point.x / 100) + "% across, " + Math.round(pin.point.y / 100) + "% down");
    return parts.length ? parts.join(", ") : "about the whole version";
  }

  function placePin(stage, point, label, className) {
    var dot = el("span", "pin" + (className ? " " + className : ""), label);
    dot.style.left = (point.x / 100) + "%";
    dot.style.top = (point.y / 100) + "%";
    dot.setAttribute("aria-hidden", "true");
    stage.appendChild(dot);
    return dot;
  }

  /* Draw a version into wrap. comments get numbered pins. opts.onPoint, when
     given, makes a picture clickable to place a pin; opts.video receives the
     video element. Returns the stage. A file that fails to load says so. */
  function drawStage(wrap, version, fileURL, comments, opts) {
    opts = opts || {};
    clear(wrap);
    var stage = el("div", "stage");
    var failed = function () {
      clear(wrap);
      var p = el("p", "bad-text", "The file for version " + version.n + " could not be loaded. It may be missing from the files folder on the studio's computer, or the link may have stopped working.");
      p.setAttribute("role", "alert");
      wrap.appendChild(p);
    };
    if (version.media === "image") {
      var img = el("img");
      img.alt = "Version " + version.n + (opts.title ? " of " + opts.title : "");
      img.addEventListener("error", failed);
      img.src = fileURL;
      stage.appendChild(img);
      if (opts.onPoint) {
        stage.classList.add("pinnable");
        img.addEventListener("click", function (ev) {
          var r = img.getBoundingClientRect();
          var x = Math.round((ev.clientX - r.left) / r.width * 10000);
          var y = Math.round((ev.clientY - r.top) / r.height * 10000);
          opts.onPoint({ x: Math.max(0, Math.min(10000, x)), y: Math.max(0, Math.min(10000, y)) });
        });
      }
    } else if (version.media === "video") {
      var vid = el("video");
      vid.controls = true;
      vid.preload = "metadata";
      vid.setAttribute("aria-label", "Version " + version.n + (opts.title ? " of " + opts.title : ""));
      vid.addEventListener("error", failed);
      vid.src = fileURL;
      stage.appendChild(vid);
      if (opts.video) opts.video(vid);
    } else {
      var box = el("div", "pdfbox");
      var a = el("a", "btn ghost", "Open the PDF (version " + version.n + ")");
      a.href = fileURL;
      a.target = "_blank";
      a.rel = "noopener";
      box.appendChild(a);
      box.appendChild(el("p", "hint", "A PDF opens in its own tab. Leave comments below with the page number they are about."));
      stage.appendChild(box);
    }
    wrap.appendChild(stage);
    (comments || []).forEach(function (c, i) {
      if (c.pin && c.pin.point && version.media !== "pdf") placePin(stage, c.pin.point, String(i + 1), c.resolved ? "done" : "");
    });
    wrap.appendChild(el("p", "fileinfo", "Version " + version.n + " · " + version.type + " · " + size(version.size) + " · fingerprint " + version.sha256));
    return stage;
  }

  function chip(code) {
    var words = { changes: "changes asked", awaiting: "awaiting review", "no-file": "no file yet", approved: "approved" };
    return el("span", "chip " + code, words[code] || code);
  }

  return { el: el, clear: clear, byId: byId, flash: flash, api: api, when: when, size: size, short: short,
    clock: clock, pinText: pinText, placePin: placePin, drawStage: drawStage, chip: chip };
})();
