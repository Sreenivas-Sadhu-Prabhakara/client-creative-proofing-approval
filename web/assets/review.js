/* Client Creative Proofing — the page a client's review link opens.
 * It talks only to /api/r/<token>: one asset, nothing else. */
(function () {
  "use strict";
  var P = Proof, el = P.el, clear = P.clear, byId = P.byId, flash = P.flash, api = P.api, when = P.when;

  var token = (location.pathname.match(/\/r\/([^/?#]+)/) || [])[1] || "";
  var base = "/api/r/" + encodeURIComponent(token);
  var data = null, shown = 0;
  var draft = null; // {x, y} placed on the picture
  var deciding = ""; // fingerprint the decision form was last drawn for: a tick never carries over to another file
  var video = null;
  var NAME_KEY = "omsme-proof-name";

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  try { byId("by").value = localStorage.getItem(NAME_KEY) || ""; } catch (e) { /* storage blocked: the field simply starts empty */ }
  byId("by").addEventListener("change", function () { try { localStorage.setItem(NAME_KEY, this.value.trim()); } catch (e) { /* not remembered */ } });

  function dead(message) {
    byId("live").hidden = true;
    var d = byId("dead");
    clear(d);
    d.appendChild(el("strong", "", "This review link is not working. "));
    d.appendChild(document.createTextNode(message));
    d.hidden = false;
    byId("title").textContent = "Review link not active";
    byId("lede").textContent = "Nothing on this page can be trusted until the studio sends you a working link.";
  }

  function load(keepVersion) {
    return api("GET", base).then(function (r) {
      data = r;
      if (!keepVersion || shown > r.versions.length) shown = r.latest;
      render();
    }).catch(function (e) {
      if (e.status === 404) dead(e.message);
      else fail(e);
    });
  }

  function render() {
    byId("dead").hidden = true;
    byId("live").hidden = false;
    byId("studio").textContent = data.studio || "Creative review";
    byId("title").textContent = data.title;
    byId("for").textContent = "For " + data.contact + (data.client ? " · " + data.client : "") + (data.studio ? " · from " + data.studio : "");
    document.title = "Review: " + data.title;
    if (!data.versions.length) {
      byId("lede").textContent = "The studio has not uploaded anything yet. Come back when they tell you a version is ready.";
      byId("live").hidden = true;
      return;
    }
    var vp = byId("ver-pick");
    clear(vp);
    data.versions.slice().reverse().forEach(function (v) {
      var o = el("option", "", "Version " + v.n + (v.n === data.latest ? " (latest)" : " (older)") + " · " + when(v.recorded));
      o.value = String(v.n);
      vp.appendChild(o);
    });
    vp.value = String(shown);
    var v = data.versions[shown - 1];
    var latest = v.n === data.latest;

    var older = byId("older");
    clear(older);
    older.hidden = latest;
    if (!latest) {
      older.appendChild(el("strong", "", "This is an older version. "));
      older.appendChild(document.createTextNode("Version " + data.latest + " is the latest. You can still comment here, but decisions are made on the latest version only."));
    }
    byId("change-note").hidden = !v.note;
    byId("change-note").textContent = v.note ? "What changed in this version: " + v.note : "";

    if (draft && v.media !== "image") draft = null;
    video = null;
    var stage = P.drawStage(byId("stagewrap"), v, base + "/file/" + v.n, v.comments, {
      title: data.title,
      onPoint: v.media === "image" ? function (pt) { draft = pt; render(); byId("text").focus(); } : null,
      video: function (vid) { video = vid; vid.addEventListener("timeupdate", timeLabel); }
    });
    if (draft) P.placePin(stage, draft, "+", "draft");

    byId("pin-help").textContent = v.media === "image" ? "Click or tap the picture to pin your comment to that spot. Numbered pins are earlier comments; grey ones are resolved." :
      v.media === "video" ? "Pause the video where you want to comment, then tick the box under the comment form." : "Open the PDF, then say which page your comment is about.";
    byId("page-field").hidden = v.media !== "pdf";
    byId("time-field").hidden = v.media !== "video";
    byId("unpin").hidden = !draft;
    byId("pin-state").textContent = draft ? "Pinned " + Math.round(draft.x / 100) + "% across and " + Math.round(draft.y / 100) + "% down (the red + on the picture)." :
      v.media === "image" ? "No pin: the comment is about the whole version." : "";
    timeLabel();

    renderComments(v);
    renderDecision(v, latest);
  }

  function timeLabel() {
    byId("time-label").textContent = "Pin it to the video's current position" + (video ? " (" + P.clock(Math.round(video.currentTime * 1000)) + ")" : "");
  }

  function renderComments(v) {
    byId("comments-head").textContent = "Comments on version " + v.n;
    var ul = byId("comments");
    clear(ul);
    if (!v.comments.length) { ul.appendChild(el("li", "empty", "No comments on this version yet.")); return; }
    v.comments.forEach(function (c, i) {
      var li = el("li", "card2" + (c.resolved ? " resolved" : ""));
      var head = el("div", "head");
      head.appendChild(el("span", "n", String(i + 1)));
      head.appendChild(el("span", "who", c.by));
      head.appendChild(el("span", "", when(c.recorded) + " · " + P.pinText(c.pin)));
      li.appendChild(head);
      li.appendChild(el("p", "text", c.text));
      li.appendChild(el("p", "sub", c.resolved ? "The studio marked this resolved " + when(c.resolved.recorded) + (c.resolved.note ? ": " + c.resolved.note : "") : "Open"));
      ul.appendChild(li);
    });
  }

  function renderDecision(v, latest) {
    byId("decide").hidden = !latest;
    if (!latest) return;
    if (v.sha256 !== deciding) { byId("confirm").checked = false; deciding = v.sha256; }
    var open = 0;
    data.versions.forEach(function (x) { x.comments.forEach(function (c) { if (!c.resolved) open++; }); });
    byId("decide-head").textContent = "Your decision on version " + v.n;
    byId("decide-what").textContent = "You are deciding on version " + v.n + ", the file with fingerprint " + P.short(v.sha256) + "…" + (open ? " " + open + " comment(s) are still open; that number is recorded with your decision." : "");
    byId("confirm-label").textContent = "I have looked at version " + v.n + " as shown above.";
    var hist = byId("history");
    clear(hist);
    v.decisions.forEach(function (d) {
      var ok = d.outcome === "approved";
      var p = el("p", "sub");
      p.appendChild(el("span", ok ? "ok-text" : "bad-text", ok ? "Approved" : "Changes asked"));
      p.appendChild(document.createTextNode(" by " + d.by + ", " + when(d.recorded) + (d.note ? ": " + d.note : "")));
      hist.appendChild(p);
    });
  }

  byId("ver-pick").addEventListener("change", function () { shown = Number(this.value) || data.latest; draft = null; render(); });
  byId("unpin").addEventListener("click", function () { draft = null; render(); });

  function name() {
    var by = byId("by").value.trim();
    if (!by) { byId("by").focus(); throw new Error("Type your name first: it is recorded with what you write."); }
    try { localStorage.setItem(NAME_KEY, by); } catch (e) { /* not remembered */ }
    return by;
  }

  byId("comment-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var v = data.versions[shown - 1], pin = {};
    try {
      var body = { version: v.n, by: name(), text: byId("text").value, pin: pin };
    } catch (e) { fail(e); return; }
    if (draft) pin.point = draft;
    if (v.media === "video" && byId("use-time").checked && video) pin.atMs = Math.round(video.currentTime * 1000);
    if (v.media === "pdf" && byId("page").value) {
      var page = Number(byId("page").value);
      if (!(page >= 1 && page === Math.floor(page))) { fail(new Error("The page must be a whole number from 1; " + byId("page").value + " is not.")); return; }
      pin.page = page;
    }
    api("POST", base + "/comments", body).then(function () {
      byId("text").value = ""; byId("page").value = ""; byId("use-time").checked = false; draft = null;
      flash("Comment added to version " + v.n + ".", "ok");
      return load(true);
    }).catch(fail);
  });

  function decide(outcome) {
    var v = data.versions[shown - 1];
    var by;
    try { by = name(); } catch (e) { fail(e); return; }
    if (!byId("confirm").checked) { fail(new Error("Tick \u201cI have looked at version " + v.n + "\u201d first.")); byId("confirm").focus(); return; }
    api("POST", base + "/decision", { version: v.n, sha256: v.sha256, by: by, outcome: outcome, note: byId("note").value }).then(function (r) {
      byId("note").value = ""; byId("confirm").checked = false;
      var box = byId("receipt");
      clear(box);
      var rc = el("div", "receipt" + (r.outcome === "approved" ? "" : " changes"));
      rc.setAttribute("role", "status");
      rc.appendChild(el("strong", "", (r.outcome === "approved" ? "Recorded: you approved version " : "Recorded: you asked for changes to version ") + r.version + "."));
      rc.appendChild(el("p", "sub", "As " + by + ", " + when(r.recorded) + ". File fingerprint " + r.sha256 + ". Record entry " + r.seq + ", hash " + r.hash.slice(0, 16) + "… Keep a screenshot of this if you want your own copy."));
      box.appendChild(rc);
      return load(true);
    }).catch(function (e) {
      fail(e);
      if (e.status === 409) load(false);
    });
  }
  byId("approve").addEventListener("click", function () { decide("approved"); });
  byId("changes").addEventListener("click", function () { decide("changes"); });

  if (!token) dead("The address has no review code in it.");
  else load(false);
})();
