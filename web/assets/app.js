/* Client Creative Proofing — the studio page.
 *
 * Every rule lives in the Go package behind /api: status, staleness, phone
 * reading, message text. This file asks for the answers and draws them; it
 * works nothing out itself, so there is no second copy to drift. */
(function () {
  "use strict";
  var P = Proof, el = P.el, clear = P.clear, byId = P.byId, flash = P.flash, api = P.api, when = P.when;

  var state = null;   // last /api/state
  var current = "";   // asset id shown on the asset tab
  var shownVersion = 0;
  var prepared = {};  // link id -> prepared message

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  /* ---------- tabs ---------- */
  function showTab(name) {
    Array.prototype.forEach.call(document.querySelectorAll("[data-tab]"), function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-tab") === name ? "true" : "false");
    });
    ["assets", "asset", "record", "settings"].forEach(function (p) { byId("panel-" + p).hidden = p !== name; });
  }
  Array.prototype.forEach.call(document.querySelectorAll("[data-tab]"), function (b) {
    b.addEventListener("click", function () { flash(""); showTab(b.getAttribute("data-tab")); });
  });

  /* ---------- load ---------- */
  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("max-upload").textContent = String(Math.round(s.maxUpload / 1048576));
      renderBanners();
      renderList();
      renderPicker();
      renderAsset();
      renderSettings();
    }).catch(fail);
  }

  function asset(id) {
    for (var i = 0; i < state.assets.length; i++) if (state.assets[i].id === id) return state.assets[i];
    return null;
  }

  function renderBanners() {
    var box = byId("banners");
    clear(box);
    if (state.broken) {
      var b = el("div", "banner");
      b.setAttribute("role", "alert");
      b.appendChild(el("strong", "", "The record does not verify. "));
      b.appendChild(document.createTextNode("Entry " + state.broken.seq + ": " + state.broken.reason + ". Nothing more can be added until the data file is replaced with your backup copy. What is shown below is what the file says, and cannot be trusted."));
      box.appendChild(b);
    }
    if (state.baseIsLocal) {
      var w = el("div", "banner warn");
      w.appendChild(el("strong", "", "Review links open on this computer only. "));
      w.appendChild(document.createTextNode("They start with " + state.reviewBase + ", which a client's phone cannot reach. See Settings & sharing before you send one."));
      box.appendChild(w);
    }
  }

  /* ---------- status in words ---------- */
  function statusLine(a) {
    var s = a.status, p = el("p", "statusline");
    p.appendChild(P.chip(s.code));
    p.appendChild(document.createTextNode(" "));
    var text;
    if (s.code === "no-file") text = "Nothing uploaded yet.";
    else if (s.code === "awaiting") text = "Version " + s.latest + " is waiting for a decision.";
    else if (s.code === "approved") text = "Version " + s.latest + " approved by " + s.approvals.map(function (v) { return v.by + (v.by.toLowerCase() === v.contact.toLowerCase() ? "" : " (through the link for " + v.contact + ")") + " on " + when(v.recorded); }).join("; ") + ".";
    else text = "Changes asked on version " + s.latest + " by " + s.changes.map(function (v) { return v.by + (v.note ? ": \u201c" + v.note + "\u201d" : ""); }).join("; ") + ".";
    p.appendChild(el("strong", "", text));
    return p;
  }

  function caveats(a) {
    var s = a.status, ul = el("ul", "caveats");
    function add(text, level) { ul.appendChild(el("li", level || "", text)); }
    if (s.code === "approved" && s.changes.length === 0) {
      s.approvals.forEach(function (v) {
        if (v.openComments > 0) add(v.by + " approved while " + v.openComments + " comment(s) were still open.", "warn");
      });
    }
    if (s.code !== "approved" && s.earlierApproved > 0) add("Version " + s.earlierApproved + " was approved earlier. That approval does not cover version " + s.latest + ".", "warn");
    if (s.code === "approved" && s.approvals.length && s.changes.length === 0 && s.waiting.length) add("Not everyone has decided: no decision yet from " + s.waiting.join(", ") + ".", "warn");
    if (s.code !== "approved" && s.waiting.length && s.latest) add("No decision yet from " + s.waiting.join(", ") + ".");
    (s.splitNames || []).forEach(function (n) {
      add("Through the link for " + n.contact + ", " + n.names.map(function (x) { return "\u201c" + x + "\u201d"; }).join(" and ") + " each have a decision standing on version " + s.latest + ". Each typed name counts as its own reviewer: if they are one person, the decision under the other name still counts.", "warn");
    });
    if (s.openLatest) add(s.openLatest + " comment(s) on version " + s.latest + " not marked resolved.", "warn");
    if (s.openEarlier) add(s.openEarlier + " comment(s) on earlier versions not marked resolved. A new version does not resolve them.", "warn");
    if (!s.activeLinks) add("No active review link: nobody can review this yet.", "bad");
    if (s.latest) {
      var untold = a.links.filter(function (l) {
        if (l.revoked || !l.phone) return false;
        var decided = a.versions[s.latest - 1].decisions.some(function (d) { return d.linkId === l.id; });
        var told = l.sent.some(function (m) { return m.version === s.latest && m.notice.purpose === "review"; });
        return !decided && !told;
      }).map(function (l) { return l.contact; });
      if (untold.length) add("Not yet marked as told about version " + s.latest + ": " + untold.join(", ") + ".");
    }
    return ul;
  }

  /* ---------- the asset list ---------- */
  function renderList() {
    var list = byId("asset-list");
    clear(list);
    byId("asset-empty").hidden = state.assets.length > 0;
    state.assets.forEach(function (a) {
      var li = el("li", "item " + a.status.code);
      var body = el("div", "body");
      body.appendChild(el("div", "name", a.title));
      var meta = [a.client || "no client named", a.status.latest ? "version " + a.status.latest : "no file", (a.status.openLatest + a.status.openEarlier) + " open comment(s)", a.status.activeLinks + " active link(s)"];
      body.appendChild(el("div", "meta", meta.join(" · ")));
      li.appendChild(P.chip(a.status.code));
      li.appendChild(body);
      var open = el("button", "btn ghost small", "Open");
      open.type = "button";
      open.setAttribute("aria-label", "Open " + a.title);
      open.addEventListener("click", function () { current = a.id; shownVersion = 0; renderPicker(); renderAsset(); showTab("asset"); });
      li.appendChild(open);
      list.appendChild(li);
    });
  }

  function renderPicker() {
    var pick = byId("asset-pick");
    clear(pick);
    var none = el("option", "", "Choose an asset");
    none.value = "";
    pick.appendChild(none);
    state.assets.forEach(function (a) {
      var o = el("option", "", a.title + (a.client ? " · " + a.client : ""));
      o.value = a.id;
      pick.appendChild(o);
    });
    if (current && !asset(current)) current = "";
    pick.value = current;
  }
  byId("asset-pick").addEventListener("change", function () { current = this.value; shownVersion = 0; prepared = {}; renderAsset(); });

  /* ---------- one asset ---------- */
  function renderAsset() {
    var a = current ? asset(current) : null;
    byId("asset-none").hidden = !!a;
    byId("asset-body").hidden = !a;
    if (!a) return;
    byId("asset-title").textContent = a.title + (a.client ? " · " + a.client : "");
    byId("print-head").textContent = "Proofing record printed " + when(new Date().toISOString()) + " from " + state.dataFile + ". Record of " + state.entries + " entries; " + (state.broken ? "the chain DOES NOT VERIFY at entry " + state.broken.seq + "." : "the hash chain verified when this page loaded.");
    var st = byId("asset-status");
    clear(st);
    st.appendChild(statusLine(a));
    st.appendChild(caveats(a));

    var vp = byId("ver-pick");
    clear(vp);
    if (!shownVersion || shownVersion > a.versions.length) shownVersion = a.versions.length;
    if (!a.versions.length) {
      var o0 = el("option", "", "Nothing uploaded yet");
      o0.value = "";
      vp.appendChild(o0);
    }
    a.versions.slice().reverse().forEach(function (v) {
      var o = el("option", "", "Version " + v.n + (v.n === a.versions.length ? " (latest)" : "") + " · " + when(v.recorded));
      o.value = String(v.n);
      vp.appendChild(o);
    });
    vp.value = shownVersion ? String(shownVersion) : "";
    if (shownVersion) byId("print-head").textContent += " This page shows version " + shownVersion + " of " + a.versions.length + "; print each version you need.";

    var wrap = byId("stagewrap");
    var v = shownVersion ? a.versions[shownVersion - 1] : null;
    if (v) {
      P.drawStage(wrap, { n: v.n, media: v.file.media, type: v.file.type, size: v.file.size, sha256: v.file.sha256 },
        "api/assets/" + encodeURIComponent(a.id) + "/versions/" + v.n + "/file", v.comments, { title: a.title });
      if (v.note) wrap.appendChild(el("p", "hint", "What changed: " + v.note));
    } else {
      clear(wrap);
      wrap.appendChild(el("p", "empty", "Upload the first version below."));
    }
    renderComments(a, v);
    renderDecisions(v);
    renderLinks(a);
    var cc = state.settings.defaultCountry === "PH" ? "0917 123 4567 or +63…" : "98765 43210 or +91…";
    byId("l-phone-hint").textContent = "optional; " + cc;
  }
  byId("ver-pick").addEventListener("change", function () { shownVersion = Number(this.value) || 0; renderAsset(); });

  function renderComments(a, v) {
    var ul = byId("comments");
    clear(ul);
    byId("comments-head").textContent = v ? "Comments on version " + v.n : "Comments";
    if (!v || !v.comments.length) { ul.appendChild(el("li", "empty", "No comments on this version.")); return; }
    v.comments.forEach(function (c, i) {
      var li = el("li", "card2" + (c.resolved ? " resolved" : ""));
      var head = el("div", "head");
      head.appendChild(el("span", "n", String(i + 1)));
      head.appendChild(el("span", "who", c.comment.by));
      head.appendChild(el("span", "", "via the link for " + c.contact + " · " + when(c.recorded) + " · " + P.pinText(c.comment.pin)));
      li.appendChild(head);
      li.appendChild(el("p", "text", c.comment.text));
      if (c.resolved) {
        li.appendChild(el("p", "sub", "Marked resolved " + when(c.resolved.recorded) + (c.resolved.note ? ": " + c.resolved.note : "")));
      } else {
        var row = el("div", "actions");
        var note = el("input");
        note.type = "text";
        note.maxLength = 2000;
        note.placeholder = "What was done (optional)";
        note.setAttribute("aria-label", "Resolution note for comment " + (i + 1));
        var go = el("button", "btn ghost small", "Mark resolved");
        go.type = "button";
        go.addEventListener("click", function () {
          go.disabled = true;
          api("POST", "api/comments/" + c.seq + "/resolve", { note: note.value })
            .then(function () { flash("Comment " + (i + 1) + " marked resolved.", "ok"); return load(); })
            .catch(function (e) { go.disabled = false; fail(e); });
        });
        row.appendChild(el("span", "warn-text", "Open"));
        row.appendChild(note);
        row.appendChild(go);
        li.appendChild(row);
      }
      ul.appendChild(li);
    });
  }

  function renderDecisions(v) {
    var ul = byId("decisions");
    clear(ul);
    if (!v || !v.decisions.length) { ul.appendChild(el("li", "empty", "No decision recorded on this version.")); return; }
    v.decisions.forEach(function (d) {
      var ok = d.decision.outcome === "approved";
      var li = el("li", "card2 " + (ok ? "approved" : "changes"));
      var head = el("div", "head");
      head.appendChild(el("span", ok ? "ok-text" : "bad-text", ok ? "Approved" : "Changes asked"));
      head.appendChild(el("span", "who", d.decision.by));
      head.appendChild(el("span", "", "via the link for " + d.contact + " · " + when(d.recorded)));
      li.appendChild(head);
      if (d.decision.note) li.appendChild(el("p", "text", d.decision.note));
      li.appendChild(el("p", "sub", "Entry " + d.seq + " · file fingerprint " + d.decision.sha256 + " · " + d.decision.openComments + " comment(s) open at the time"));
      ul.appendChild(li);
    });
  }

  /* ---------- links and messages ---------- */
  function renderLinks(a) {
    var ul = byId("links");
    clear(ul);
    if (!a.links.length) { ul.appendChild(el("li", "empty", "No review links yet.")); return; }
    a.links.forEach(function (l) {
      var li = el("li", "card2" + (l.revoked ? " revoked" : ""));
      var head = el("div", "head");
      head.appendChild(el("span", "who", l.contact));
      head.appendChild(el("span", "", (l.phone ? "WhatsApp " + showPhone(l.phone) : "no WhatsApp number") + " · issued " + when(l.issued)));
      head.appendChild(el("span", l.revoked ? "bad-text" : "ok-text", l.revoked ? "Revoked " + when(l.revoked) : "Active"));
      li.appendChild(head);
      if (l.revoked && l.revokeNote) li.appendChild(el("p", "sub", "Reason: " + l.revokeNote));
      if (!l.revoked) {
        var url = el("input", "noprint"); // a printed record must not carry a working link
        url.type = "text";
        url.readOnly = true;
        url.value = state.reviewBase + "/r/" + l.token;
        url.setAttribute("aria-label", "Review link for " + l.contact);
        url.addEventListener("focus", function () { url.select(); });
        li.appendChild(url);
      }
      l.sent.forEach(function (m) {
        li.appendChild(el("p", "sub", "You marked as sent " + when(m.recorded) + ": " + (m.notice.purpose === "review" ? "review request" : "decision receipt") + " for version " + m.version + " to " + showPhone(m.notice.phone) + "."));
      });
      if (!l.revoked) {
        var row = el("div", "actions");
        if (l.phone) {
          var prep = el("button", "btn ghost small", "Prepare WhatsApp message");
          prep.type = "button";
          prep.addEventListener("click", function () {
            api("GET", "api/links/" + l.id + "/message").then(function (m) { prepared[l.id] = m; renderAsset(); }).catch(fail);
          });
          row.appendChild(prep);
        }
        var rev = el("button", "btn danger small", "Revoke");
        rev.type = "button";
        rev.addEventListener("click", function () {
          var why = window.prompt("Revoke " + l.contact + "'s link? It stops working at once and cannot be re-opened. Reason (optional):", "");
          if (why === null) return;
          api("POST", "api/links/" + l.id + "/revoke", { note: why }).then(function () { flash("Link revoked.", "ok"); delete prepared[l.id]; return load(); }).catch(fail);
        });
        row.appendChild(rev);
        li.appendChild(row);
      }
      var m = prepared[l.id];
      if (m && !l.revoked) li.appendChild(messageBox(l, m));
      ul.appendChild(li);
    });
  }

  function showPhone(d) {
    if (d.length === 12 && d.indexOf("91") === 0) return "+91 " + d.slice(2, 7) + " " + d.slice(7);
    if (d.length === 12 && d.indexOf("63") === 0) return "+63 " + d.slice(2, 5) + " " + d.slice(5, 8) + " " + d.slice(8);
    return "+" + d;
  }

  function messageBox(l, m) {
    var box = el("div", "msg");
    var head = el("div", "head");
    head.appendChild(el("span", "warn-text", m.alreadySent ? "Prepared. You marked this same message as sent before." : "Prepared, not sent."));
    head.appendChild(el("span", "", (m.purpose === "review" ? "Review request" : "Decision receipt") + " for version " + m.version + " · to " + m.phoneShown + " — check this is " + l.contact + "'s number"));
    box.appendChild(head);
    box.appendChild(el("p", "text", m.text));
    var row = el("div", "actions");
    var wa = el("a", "btn primary small", "Open in WhatsApp");
    wa.href = m.url;
    wa.target = "_blank";
    wa.rel = "noopener noreferrer";
    row.appendChild(wa);
    var sent = el("button", "btn ghost small", "I have sent it");
    sent.type = "button";
    sent.addEventListener("click", function () {
      sent.disabled = true;
      api("POST", "api/links/" + l.id + "/sent", { purpose: m.purpose, version: m.version, text: m.text })
        .then(function () { delete prepared[l.id]; flash("Recorded that you sent it. The tool itself sent nothing.", "ok"); return load(); })
        .catch(function (e) { sent.disabled = false; delete prepared[l.id]; fail(e); load(); });
    });
    row.appendChild(sent);
    box.appendChild(row);
    box.appendChild(el("p", "sub", "Opening WhatsApp sends nothing by itself: you press send there. Mark it sent only after you have."));
    return box;
  }

  /* ---------- forms ---------- */
  byId("asset-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "api/assets", { title: byId("a-title").value, client: byId("a-client").value }).then(function (e) {
      byId("a-title").value = ""; byId("a-client").value = "";
      current = e.asset; shownVersion = 0;
      flash("Asset added. Upload its first version, then issue a review link.", "ok");
      return load().then(function () { showTab("asset"); });
    }).catch(fail);
  });

  byId("upload-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var file = byId("u-file").files[0];
    if (!file) { fail(new Error("Choose a file first.")); return; }
    if (file.size > state.maxUpload) { fail(new Error(file.name + " is " + P.size(file.size) + ", over the " + P.size(state.maxUpload) + " limit.")); return; }
    var form = new FormData();
    form.append("note", byId("u-note").value);
    form.append("file", file);
    var go = byId("u-go");
    go.disabled = true;
    flash("Uploading " + file.name + "…");
    api("POST", "api/assets/" + encodeURIComponent(current) + "/versions", form, true).then(function (e) {
      byId("u-file").value = ""; byId("u-note").value = "";
      shownVersion = e.version; prepared = {};
      flash("Uploaded as version " + e.version + " (fingerprint " + P.short(e.file.sha256) + "…). Nobody has been told yet: prepare a message for each contact below.", "ok");
      return load();
    }).catch(fail).then(function () { go.disabled = false; });
  });

  byId("link-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "api/assets/" + encodeURIComponent(current) + "/links", { contact: byId("l-contact").value, phone: byId("l-phone").value }).then(function (e) {
      byId("l-contact").value = ""; byId("l-phone").value = "";
      flash("Link issued to " + e.link.contact + (e.link.phone ? " (WhatsApp " + showPhone(e.link.phone) + ")" : "") + ".", "ok");
      return load();
    }).catch(fail);
  });

  byId("print").addEventListener("click", function () { window.print(); });

  /* ---------- record ---------- */
  byId("verify").addEventListener("click", function () {
    var out = byId("verify-out");
    clear(out);
    out.appendChild(el("p", "hint", "Checking every entry and re-reading every file…"));
    api("GET", "api/verify").then(function (v) {
      clear(out);
      var chain = el("div", v.broken ? "banner" : "receipt");
      chain.setAttribute("role", "status");
      chain.appendChild(el("strong", v.broken ? "bad-text" : "ok-text", v.broken ? "The chain breaks at entry " + v.broken.seq + "." : "All " + v.entries + " entries verify."));
      chain.appendChild(el("p", "sub", v.broken ? v.broken.reason : "Each one hashes to what it says and links to the one before it. Checked " + when(v.checked) + "."));
      out.appendChild(chain);
      var files = el("div", v.bad ? "banner" : "receipt");
      files.appendChild(el("strong", v.bad ? "bad-text" : "ok-text", v.files.length === 0 ? "No files uploaded yet." : v.bad ? v.bad + " of " + v.files.length + " stored files do not match their fingerprint." : "All " + v.files.length + " stored files match their fingerprint."));
      var ul = el("ul", "caveats");
      v.files.forEach(function (f) {
        ul.appendChild(el("li", f.ok ? "" : "bad", f.title + ", version " + f.version + ": " + (f.ok ? "matches " + P.short(f.sha256) + "…" : f.problem)));
      });
      files.appendChild(ul);
      out.appendChild(files);
    }).catch(fail);
  });

  /* ---------- settings ---------- */
  function renderSettings() {
    byId("s-studio").value = state.settings.studio || "";
    byId("s-base").value = state.settings.shareBase || "";
    byId("s-country").value = state.settings.defaultCountry;
  }
  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "api/settings", { studio: byId("s-studio").value, shareBase: byId("s-base").value, defaultCountry: byId("s-country").value })
      .then(function () { flash("Settings saved. Links already copied keep the old address.", "ok"); prepared = {}; return load(); }).catch(fail);
  });

  load();
})();
