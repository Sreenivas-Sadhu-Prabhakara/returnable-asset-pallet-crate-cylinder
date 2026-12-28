/* Returnable Asset Ledger — the interface. Every figure comes from the local
   API, which replays the ledger; this file formats and submits, and holds no
   balance of its own. All text from the data file is set with textContent. */
(function () {
  "use strict";

  var S = null;          // last /api/state
  var scanned = [];      // tags scanned into the record form: {key,label,status}
  var dateTouched = false;
  var asofTouched = false; // "As of" follows today until the user picks a day
  var cancelId = "";

  // ---------- helpers ----------
  function $(id) { return document.getElementById(id); }
  function h(tag, attrs, kids) {
    var el = document.createElement(tag);
    if (attrs) for (var k in attrs) {
      if (k === "text") el.textContent = attrs[k];
      else if (k === "cls") el.className = attrs[k];
      else if (k === "on") for (var ev in attrs.on) el.addEventListener(ev, attrs.on[ev]);
      else el.setAttribute(k, attrs[k]);
    }
    (kids || []).forEach(function (c) { if (c != null) el.appendChild(typeof c === "string" ? document.createTextNode(c) : c); });
    return el;
  }
  function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); return el; }
  function key(s) { return String(s || "").toUpperCase().replace(/[^\p{L}\p{N}]/gu, ""); }
  function localToday() {
    var d = new Date(), m = String(d.getMonth() + 1).padStart(2, "0"), day = String(d.getDate()).padStart(2, "0");
    return d.getFullYear() + "-" + m + "-" + day;
  }

  function api(path, body) {
    var opt = body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
    return fetch(path, opt).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (j) {
        if (!res.ok) throw new Error(j.error || ("the tool answered " + res.status));
        return j;
      });
    });
  }

  function flash(msg, level) {
    var f = $("flash");
    f.textContent = msg; f.hidden = false; f.setAttribute("data-level", level || "ok");
  }

  // Money arrives as integer minor units. Grouping follows the currency:
  // Indian lakh grouping for rupees, thousands for pesos.
  function group(digits, indian) {
    if (digits.length <= 3) return digits;
    if (!indian) return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    var last = digits.slice(-3), rest = digits.slice(0, -3);
    return rest.replace(/\B(?=(\d{2})+(?!\d))/g, ",") + "," + last;
  }
  function money(m) {
    var cur = (S && S.currency) || { code: "INR", symbol: "₹" };
    var neg = m < 0, v = Math.abs(m);
    var s = group(String(Math.floor(v / 100)), cur.code === "INR") + "." + String(v % 100).padStart(2, "0");
    return (neg ? "−" : "") + cur.symbol + s;
  }
  function custName(code) {
    var c = (S.customers || []).find(function (x) { return x.code === code; });
    return c ? c.name + " (" + code + ")" : code + " (not in the customer list)";
  }
  function tagLabel(k) { var t = (S.tags || []).find(function (x) { return x.key === k; }); return t ? t.label : k; }
  function typeOf(code) { return (S.types || []).find(function (t) { return t.code === code; }); }
  function kindLabel(k) {
    return { issue: "Issue", "return": "Return", lost: "Lost", deposit_in: "Deposit received", deposit_out: "Deposit refunded", cancel: "Cancel" }[k] || k;
  }
  function depositWord(k) {
    return { issue: "collected", "return": "refunded", lost: "forfeited", deposit_in: "received", deposit_out: "refunded" }[k] || "";
  }

  // A table that stacks into labelled rows on a phone (no sideways scroll).
  function table(head, rows, cls) {
    var t = h("table", { cls: "breakdown stack " + (cls || "") });
    t.appendChild(h("thead", null, [h("tr", null, head.map(function (c) { return h("th", { cls: c.num ? "num" : "", text: c.t }); }))]));
    var tb = h("tbody");
    rows.forEach(function (r) {
      var tr = h("tr", r.cls ? { cls: r.cls } : null);
      r.cells.forEach(function (v, i) {
        var td = h("td", { cls: head[i].num ? "num" : "", "data-label": head[i].t });
        if (v instanceof Node) td.appendChild(v); else td.textContent = v == null ? "" : String(v);
        tr.appendChild(td);
      });
      tb.appendChild(tr);
    });
    t.appendChild(tb);
    return h("div", { cls: "tablewrap", tabindex: "0", role: "region", "aria-label": head.map(function (c) { return c.t; }).slice(0, 3).join(", ") + " table" }, [t]);
  }

  // ---------- tabs ----------
  function showTab(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      $("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    if (name === "record") defaultDate();
    if (name === "holds") loadHolds();
    if (name === "ledger") renderLedger();
    if (name === "labels") renderLabels();
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { showTab(b.getAttribute("data-tab")); });
  });

  // "Today" is taken when the form is shown, not when the page loaded, so a
  // page left open overnight does not offer yesterday.
  function defaultDate() { if (!dateTouched) $("e-date").value = localToday(); }
  document.addEventListener("visibilitychange", function () { if (!document.hidden) defaultDate(); });
  $("e-date").addEventListener("input", function () { dateTouched = true; });

  // ---------- state ----------
  function refresh() {
    return api("api/state").then(function (st) {
      S = st;
      $("data-file").textContent = st.dataFile;
      $("data-file-2").textContent = st.dataFile;
      var re = $("replay-error");
      re.hidden = !st.replayError;
      re.textContent = st.replayError ? "The ledger file does not replay: " + st.replayError + " Nothing below can be trusted until this is fixed. Restore your backup." : "";
      document.querySelectorAll(".pre.cur, #cur-sym").forEach(function (e) { e.textContent = st.currency.symbol; });
      if (!asofTouched) $("asof").value = st.today;
      fillSelects();
      renderCustomers(); renderTypes(); renderTags(); renderRules(); renderSettings();
      var active = document.querySelector("[data-tab][aria-pressed=true]").getAttribute("data-tab");
      if (active === "holds") loadHolds();
      if (active === "ledger") renderLedger();
      if (active === "labels") renderLabels();
    }).catch(function (e) { flash("Could not load the ledger: " + e.message, "bad"); });
  }

  function options(sel, items, placeholder) {
    var was = sel.value;
    clear(sel);
    if (placeholder) sel.appendChild(h("option", { value: "", text: placeholder }));
    items.forEach(function (it) { sel.appendChild(h("option", { value: it.value, text: it.text })); });
    if (items.some(function (it) { return it.value === was; })) sel.value = was;
  }
  function fillSelects() {
    var custs = S.customers.map(function (c) { return { value: c.code, text: c.name + " · " + c.code }; });
    options($("e-customer"), custs, "Choose a customer");
    options($("l-customer"), custs, "Whole ledger (all customers)");
    var types = S.types.map(function (t) { return { value: t.code, text: t.name + " · " + t.code + (t.tagged ? " (tagged)" : "") }; });
    options($("e-type"), types, "Choose an asset type");
    var tagged = S.types.filter(function (t) { return t.tagged; }).map(function (t) { return { value: t.code, text: t.name + " · " + t.code }; });
    options($("g-type"), tagged, tagged.length ? "Choose a tagged type" : "Add a tagged type first");
    options($("q-type"), tagged, tagged.length ? "Choose a tagged type" : "Add a tagged type first");
    options($("s-currency"), S.currencies.map(function (c) { return { value: c.code, text: c.code + " (" + c.symbol + ", " + c.minor + ")" }; }));
    $("s-currency").value = S.currency.code;
    syncRecordForm();
  }

  // ---------- who holds what ----------
  // A page left open overnight must not keep showing yesterday as "today".
  function syncAsOf() { if (!asofTouched) $("asof").value = localToday(); }
  function loadHolds() {
    syncAsOf();
    var asOf = $("asof").value;
    $("csv-outstanding").setAttribute("href", "api/outstanding.csv?asOf=" + encodeURIComponent(asOf));
    api("api/summary?asOf=" + encodeURIComponent(asOf)).then(renderHolds).catch(function (e) {
      clear($("holders")).appendChild(h("p", { cls: "flash", "data-level": "bad", text: "Could not work out the balances: " + e.message }));
      clear($("totals")); clear($("type-totals"));
    });
  }
  $("asof").addEventListener("change", function () { asofTouched = !!$("asof").value; loadHolds(); });

  function stat(n, l, cls) { return h("div", { cls: "c " + (cls || "") }, [h("div", { cls: "n", text: n }), h("div", { cls: "l", text: l })]); }

  function renderHolds(sum) {
    var gap = sum.heldMinor - sum.expectedMinor;
    var units = sum.types.reduce(function (a, t) { return a + t.out; }, 0);
    clear($("totals")).append(
      stat(String(units), "units out on " + sum.asOf, units ? "amber" : "grey"),
      stat(money(sum.heldMinor), "deposit held", "grey"),
      stat(money(sum.expectedMinor), "deposit at issue rates on what is out", "grey"),
      stat(money(gap), gap < 0 ? "held is short by" : "held minus at-issue-rates", gap < 0 ? "red" : "green"),
      stat(money(sum.forfeitedMinor), "deposit forfeited" + (S.currency.code === "INR" && sum.forfeitedMinor ? " · GST may apply" : ""), sum.forfeitedMinor ? "amber" : "grey")
    );
    var tt = $("type-totals"); clear(tt);
    if (sum.types.length) {
      tt.appendChild(table([{ t: "Asset type" }, { t: "Out with customers", num: 1 }, { t: "Written off lost", num: 1 }, { t: "Tags registered", num: 1 }, { t: "In the yard", num: 1 }],
        sum.types.map(function (t) {
          return { cells: [t.name + " · " + t.type, t.out, t.lost, t.tagged ? t.registered : "counted, not tagged", t.inYard < 0 ? "not tracked for counted types" : t.inYard] };
        })));
    }
    var box = $("holders"); clear(box);
    if (!S.customers.length) { box.appendChild(h("p", { cls: "empty", text: "No customers yet. Add them under Customers, and your asset types under Assets & tags, then record an issue." })); return; }
    if (!sum.entries) box.appendChild(h("p", { cls: "empty", text: "Nothing is recorded on or before " + sum.asOf + ". This is an empty ledger, not a clean one." }));
    sum.customers.forEach(function (c) {
      var card = h("article", { cls: "holder" + (c.over90 ? " old" : "") });
      var head = h("div", { cls: "hhead" }, [
        h("h3", { text: c.customer.name }), h("span", { cls: "basis", text: c.customer.code }),
        h("span", { cls: "sp" }),
        h("button", { type: "button", cls: "btn ghost small", text: "Statement", on: { click: function () { $("l-customer").value = c.customer.code; showTab("ledger"); } } })
      ]);
      card.appendChild(head);
      card.appendChild(h("p", { cls: "hsum" }, [
        c.out ? (c.out + " unit(s) out, oldest " + c.oldestDays + " day(s). ") : ("Holds nothing on " + sum.asOf + " according to this ledger. "),
        "Deposit held " + money(c.heldMinor) + ", at issue rates " + money(c.expectedMinor) + "."
      ]));
      if (c.lines.length) {
        card.appendChild(table([{ t: "Type" }, { t: "Out", num: 1 }, { t: sum.buckets[0], num: 1 }, { t: sum.buckets[1], num: 1 }, { t: sum.buckets[2], num: 1 }, { t: sum.buckets[3], num: 1 }, { t: "Oldest issue" }, { t: "Deposit at issue rates", num: 1 }, { t: "Lost", num: 1 }],
          c.lines.map(function (l) {
            var name = l.name || l.type;
            var cell = l.tags.length ? h("span", null, [name, h("span", { cls: "sub2", text: l.tags.join(", ") })]) : name;
            return { cells: [cell, l.out, l.buckets[0], l.buckets[1], l.buckets[2], l.buckets[3], l.oldest || "—", money(l.expectedMinor), l.lost] };
          })));
      }
      if (c.flags.length) card.appendChild(h("ul", { cls: "flags" }, c.flags.map(function (f) { return h("li", { text: f }); })));
      if (c.lookAlikes.length) card.appendChild(h("p", { cls: "lookalike", text: "Looks like another customer: " + c.lookAlikes.map(custName).join("; ") + ". Check entries were not split between them." }));
      if (c.forfeitedMinor && S.currency.code === "INR") card.appendChild(h("p", { cls: "gstmark", text: money(c.forfeitedMinor) + " deposit forfeited: GST may be due on it (CGST Act s. 2(31)). Take it to your accountant." }));
      box.appendChild(card);
    });
  }

  // ---------- record ----------
  function syncRecordForm() {
    if (!S) return;
    var kind = $("e-kind").value, moneyOnly = kind === "deposit_in" || kind === "deposit_out";
    var t = typeOf($("e-type").value);
    $("f-type").hidden = moneyOnly;
    $("f-qty").hidden = moneyOnly || (t && t.tagged);
    $("f-tags").hidden = moneyOnly || !(t && t.tagged);
    $("lost-gst").hidden = !(kind === "lost" && S.currency.code === "INR");
    $("deposit-label").textContent = moneyOnly ? "Amount" : "Deposit " + depositWord(kind);
    var hint = "";
    if (kind === "issue") hint = t ? "leave blank for quantity × " + money(t.depositMinor) + " each; type 0 if none was taken" : "leave blank to use the type's deposit per unit";
    else if (kind === "return") hint = "leave blank to refund the deposit taken on these units, oldest issue first; type the amount if you refunded something else";
    else if (kind === "lost") hint = "leave blank to forfeit the deposit taken on these units; type 0 if you keep none";
    else hint = "required";
    $("deposit-hint").textContent = hint;
    renderScanned();
  }
  // A value typed for one kind or type must not carry over to another.
  $("e-kind").addEventListener("change", function () { $("e-deposit").value = ""; syncRecordForm(); });
  $("e-type").addEventListener("change", function () { scanned = []; $("e-qty").value = ""; $("e-deposit").value = ""; syncRecordForm(); });
  $("e-customer").addEventListener("change", function () { scanned.forEach(describeTag); renderScanned(); });

  function describeTag(s) {
    var kind = $("e-kind").value, cust = $("e-customer").value, st = s.state;
    s.warn = "";
    if (st.status === "out") s.text = "with " + custName(st.customer) + " since " + st.since;
    else if (st.status === "lost") s.text = "written off as lost (" + st.entryId + ")";
    else s.text = "in the yard";
    if (kind === "issue" && st.status !== "in") s.warn = "cannot be issued: " + s.text;
    if ((kind === "return" || kind === "lost") && !(st.status === "out" && st.customer === cust)) s.warn = "not with this customer: " + s.text;
    if (s.type !== $("e-type").value) s.warn = "this tag is a " + s.type + ", not the type chosen above";
  }
  function renderScanned() {
    var ul = clear($("scanned"));
    scanned.forEach(function (s, i) {
      ul.appendChild(h("li", { cls: s.warn ? "warn" : "" }, [
        h("strong", { text: s.label }), " ", h("span", { text: s.warn || s.text }), " ",
        h("button", { type: "button", cls: "linkbtn", text: "remove", "aria-label": "Remove " + s.label, on: { click: function () { scanned.splice(i, 1); renderScanned(); } } })
      ]));
    });
    if (scanned.length) ul.appendChild(h("li", { cls: "count", text: scanned.length + " tag(s) in this entry" }));
  }
  $("e-scan").addEventListener("keydown", function (ev) {
    if (ev.key !== "Enter") return;
    ev.preventDefault();
    var raw = this.value.trim(), input = this;
    if (!raw) return;
    if (scanned.some(function (s) { return s.key === key(raw); })) { flash(raw + " is already in this entry.", "bad"); input.value = ""; return; }
    api("api/tag?code=" + encodeURIComponent(raw)).then(function (rep) {
      var s = { key: rep.tag.key, label: rep.tag.label, type: rep.tag.type, state: rep.state };
      describeTag(s); scanned.push(s); renderScanned(); input.value = "";
    }).catch(function (e) { flash(e.message, "bad"); input.select(); });
  });

  $("entry-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var kind = $("e-kind").value, t = typeOf($("e-type").value);
    var d = { kind: kind, onDate: $("e-date").value, customer: $("e-customer").value, type: $("e-type").value,
      qty: 0, tags: [], deposit: $("e-deposit").value, challan: $("e-challan").value, note: $("e-note").value };
    if (kind === "deposit_in" || kind === "deposit_out") d.type = "";
    else if (t && t.tagged) d.tags = scanned.map(function (s) { return s.key; });
    else {
      // parseInt would quietly turn 2.5 into 2; a quantity is whole units or it is refused.
      var q = $("e-qty").value.trim();
      if (q !== "" && !/^\d+$/.test(q)) { flash("Not recorded: the quantity must be a whole number of units; " + q + " was typed.", "bad"); return; }
      d.qty = q === "" ? 0 : Number(q);
    }
    api("api/entry", d).then(function (e) {
      var msg = e.id + " recorded: " + kindLabel(e.kind) + " " + (e.qty ? e.qty + " " + e.type + " " : "") + "for " + custName(e.customer) + ", deposit " + depositWord(e.kind) + " " + money(e.depositMinor) + (e.depositFromRate ? (e.kind === "issue" ? " (worked out from the per-unit deposit)" : " (the deposit taken on these units, worked out by the tool)") : "") + ".";
      flash(msg, "ok");
      scanned = []; ["e-qty", "e-deposit", "e-challan", "e-note"].forEach(function (id) { $(id).value = ""; });
      dateTouched = false; defaultDate();
      refresh();
    }).catch(function (e) { flash("Not recorded: " + e.message, "bad"); });
  });

  // ---------- ledger & statements ----------
  function entryCells(e, cancelledBy) {
    var what = kindLabel(e.kind);
    if (e.kind === "cancel") what += " " + e.cancels;
    var detail = e.kind === "cancel" ? ("Reason: " + e.reason) : ((e.qty ? e.qty + " × " + e.type : "") + (e.tags && e.tags.length ? " · " + e.tags.map(tagLabel).join(", ") : ""));
    var extra = [e.challan ? "Challan " + e.challan : "", e.note].filter(Boolean).join(" · ");
    var dep = e.kind === "cancel" ? "" : money(e.depositMinor) + " " + depositWord(e.kind) + (e.depositFromRate ? " (worked out)" : "");
    var gone = cancelledBy[e.id];
    var act = (!gone && e.kind !== "cancel") ? h("button", { type: "button", cls: "linkbtn", text: "Cancel…", "aria-label": "Cancel entry " + e.id, on: { click: function () { openCancel(e); } } }) : (gone ? h("span", { cls: "struck-note", text: "cancelled by " + gone }) : "");
    return [e.id, e.onDate, String(e.recordedAt).replace("T", " ").replace("Z", " UTC"), what, h("span", null, [detail, extra ? h("span", { cls: "sub2", text: extra }) : null]), dep, act];
  }
  var ledgerHead = [{ t: "Entry" }, { t: "Date" }, { t: "Recorded" }, { t: "What" }, { t: "Detail" }, { t: "Deposit", num: 1 }, { t: "" }];

  function renderLedger() {
    if (!S) return;
    syncAsOf();
    var code = $("l-customer").value, list = clear($("ledger-list")), head = clear($("statement-head"));
    $("csv-statement").hidden = !code;
    if (!code) {
      if (!S.entries.length) { list.appendChild(h("p", { cls: "empty", text: "No entries recorded yet." })); return; }
      var rows = S.entries.slice().sort(function (a, b) { return a.onDate < b.onDate ? -1 : a.onDate > b.onDate ? 1 : a.seq - b.seq; })
        .map(function (e) {
          var cells = entryCells(e, S.cancelledBy);
          cells.splice(3, 0, e.customer);
          return { cls: S.cancelledBy[e.id] ? "struck" : "", cells: cells };
        });
      var hd = ledgerHead.slice(); hd.splice(3, 0, { t: "Customer" });
      list.appendChild(table(hd, rows, "ledger"));
      list.appendChild(h("p", { cls: "hint", text: "Struck-through entries were cancelled and are not counted. They stay in the file for ever. \"Date\" is the day it happened; \"Recorded\" is when it was typed in." }));
      return;
    }
    $("csv-statement").setAttribute("href", "api/statement.csv?customer=" + encodeURIComponent(code) + "&asOf=" + encodeURIComponent($("asof").value));
    api("api/statement?customer=" + encodeURIComponent(code) + "&asOf=" + encodeURIComponent($("asof").value)).then(function (st) {
      head.append(
        h("h3", { cls: "sub", text: "Statement: " + st.customer.name + " (" + st.customer.code + ")" + (S.business ? " · from " + S.business : "") }),
        h("p", { cls: "hint", text: "As of " + st.asOf + ". Deposit held now " + money(st.heldMinor) + ". Balance after each entry is replayed from the ledger." })
      );
      if (!st.steps.length) { list.appendChild(h("p", { cls: "empty", text: "No entries for this customer on or before " + st.asOf + "." })); }
      else {
        var types = S.types.filter(function (t) { return st.steps.some(function (s) { return s.balance[t.code] !== undefined; }); });
        var hd = ledgerHead.slice(0, 6).concat(types.map(function (t) { return { t: "Holds " + t.code, num: 1 }; }), [{ t: "Deposit held", num: 1 }, { t: "" }]);
        list.appendChild(table(hd, st.steps.map(function (s) {
          var cells = entryCells(s.entry, S.cancelledBy), act = cells.pop();
          return { cells: cells.concat(types.map(function (t) { return s.balance[t.code] || 0; }), [money(s.heldMinor), act]) };
        }), "ledger"));
      }
      if (st.cancelled.length) {
        list.appendChild(h("h3", { cls: "sub", text: "Cancelled entries (not counted)" }));
        list.appendChild(table(ledgerHead, st.cancelled.map(function (e) { return { cls: "struck", cells: entryCells(e, S.cancelledBy) }; }), "ledger"));
      }
    }).catch(function (e) { list.appendChild(h("p", { cls: "flash", "data-level": "bad", text: e.message })); });
  }
  $("l-customer").addEventListener("change", function () { $("cancel-box").hidden = true; renderLedger(); });
  $("print-st").addEventListener("click", function () { window.print(); });

  function openCancel(e) {
    cancelId = e.id;
    $("cancel-title").textContent = "Cancel " + e.id + " (" + kindLabel(e.kind) + ", " + e.onDate + ", " + e.customer + ")";
    $("c-reason").value = ""; $("cancel-box").hidden = false; $("c-reason").focus();
  }
  $("c-close").addEventListener("click", function () { $("cancel-box").hidden = true; });
  $("c-go").addEventListener("click", function () {
    api("api/entry", { kind: "cancel", onDate: localToday(), cancels: cancelId, reason: $("c-reason").value }).then(function (e) {
      flash(e.id + " cancels " + e.cancels + ". Record the correct entry under Record an entry, if there is one.", "ok");
      $("cancel-box").hidden = true; refresh();
    }).catch(function (e) { flash("Not cancelled: " + e.message, "bad"); });
  });

  // ---------- customers ----------
  function renderCustomers() {
    var box = clear($("cust-list"));
    if (!S.customers.length) { box.appendChild(h("p", { cls: "empty", text: "No customers yet." })); return; }
    box.appendChild(table([{ t: "Code" }, { t: "Name" }, { t: "Note" }], S.customers.map(function (c) { return { cells: [c.code, c.name, c.note] }; })));
  }
  $("cust-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("api/customer", { code: $("cu-code").value, name: $("cu-name").value, note: $("cu-note").value }).then(function (r) {
      var msg = "Saved " + r.customer.name + " as " + r.customer.code + ".";
      if (r.renamedFrom) msg = r.customer.code + " was " + r.renamedFrom + " and is now renamed " + r.customer.name + ". Everything recorded under " + r.customer.code + " now shows under the new name. If this is a different customer, save them under their own code and put the old name back.";
      if (r.lookAlikes && r.lookAlikes.length) msg += " Looks like: " + r.lookAlikes.join(", ") + ". If that is the same customer, use that code instead.";
      flash(msg, r.renamedFrom || (r.lookAlikes && r.lookAlikes.length) ? "bad" : "ok");
      ["cu-code", "cu-name", "cu-note"].forEach(function (id) { $(id).value = ""; });
      refresh();
    }).catch(function (e) { flash("Not saved: " + e.message, "bad"); });
  });

  // ---------- asset types & tags ----------
  function renderTypes() {
    var box = clear($("type-list"));
    if (!S.types.length) { box.appendChild(h("p", { cls: "empty", text: "No asset types yet. Add one above, such as a 24-bottle crate or a 14.2 kg cylinder." })); return; }
    box.appendChild(table([{ t: "Code" }, { t: "Name" }, { t: "Tracked" }, { t: "Deposit per unit (new issues)", num: 1 }],
      S.types.map(function (t) { return { cells: [t.code, t.name, t.tagged ? "by tag" : "by count", money(t.depositMinor)] }; })));
  }
  $("type-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("api/type", { code: $("t-code").value, name: $("t-name").value, tagged: $("t-tagged").checked, deposit: $("t-deposit").value || "0" }).then(function (t) {
      flash("Saved asset type " + t.code + " with a deposit of " + money(t.depositMinor) + " per unit for new issues.", "ok");
      ["t-code", "t-name", "t-deposit"].forEach(function (id) { $(id).value = ""; }); $("t-tagged").checked = false;
      refresh();
    }).catch(function (e) { flash("Not saved: " + e.message, "bad"); });
  });

  function tagPreview() {
    var list = $("g-list").value.trim(), n = parseInt($("g-count").value, 10), w = parseInt($("g-width").value, 10) || 4, st = parseInt($("g-start").value, 10);
    if (list) { $("g-preview").textContent = list.split(/\n+/).filter(Boolean).length + " serial(s) pasted; the prefix and numbers are ignored."; return; }
    if (!n || isNaN(st)) { $("g-preview").textContent = ""; return; }
    var p = $("g-prefix").value.trim();
    $("g-preview").textContent = "Will register " + n + " tag(s): " + p + String(st).padStart(w, "0") + (n > 1 ? " to " + p + String(st + n - 1).padStart(w, "0") : "") + ".";
  }
  ["g-prefix", "g-start", "g-count", "g-width", "g-list"].forEach(function (id) { $(id).addEventListener("input", tagPreview); });
  $("tag-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var list = $("g-list").value.split(/\n+/).map(function (s) { return s.trim(); }).filter(Boolean);
    var body = { type: $("g-type").value, labels: list, prefix: $("g-prefix").value, start: parseInt($("g-start").value, 10) || 0, count: parseInt($("g-count").value, 10) || 0, width: parseInt($("g-width").value, 10) || 0 };
    api("api/tags", body).then(function (tags) {
      flash("Registered " + tags.length + " tag(s): " + tags[0].label + (tags.length > 1 ? " to " + tags[tags.length - 1].label : "") + ". Print their labels under QR labels.", "ok");
      ["g-prefix", "g-start", "g-count", "g-list"].forEach(function (id) { $(id).value = ""; }); tagPreview();
      refresh();
    }).catch(function (e) { flash("No tags registered: " + e.message, "bad"); });
  });

  function renderTags() {
    var box = clear($("tag-list"));
    if (!S.tags.length) return;
    box.appendChild(h("h3", { cls: "sub", text: S.tags.length + " registered tag(s), status today" }));
    box.appendChild(table([{ t: "Tag" }, { t: "Type" }, { t: "Status" }, { t: "Since" }], S.tags.map(function (t) {
      var where = t.status === "out" ? "with " + custName(t.customer) : t.status === "lost" ? "lost (" + t.entryId + ")" : t.status === "in" ? "in the yard" : "unknown: the ledger does not replay";
      return { cells: [t.label, t.type, where, t.since || ""] };
    })));
  }
  $("g-find").addEventListener("keydown", function (ev) {
    if (ev.key !== "Enter") return;
    ev.preventDefault();
    var box = clear($("tag-answer"));
    api("api/tag?code=" + encodeURIComponent(this.value)).then(function (rep) {
      var s = rep.state, line = s.status === "out" ? "is with " + custName(s.customer) + " since " + s.since + " (" + s.entryId + ")" : s.status === "lost" ? "was written off as lost in " + s.entryId : "is in the yard";
      box.append(h("p", { cls: "verdict-line", text: rep.tag.label + " (" + rep.tag.type + ") " + line + "." }),
        h("p", { cls: "hint", text: "Moves: " + (rep.history.length ? rep.history.map(function (e) { return e.onDate + " " + kindLabel(e.kind) + " " + e.customer + " (" + e.id + ")"; }).join(" · ") : "none recorded") }));
    }).catch(function (e) { box.appendChild(h("p", { cls: "flash", "data-level": "bad", text: e.message })); });
  });

  // ---------- QR labels ----------
  function renderLabels() {
    if (!S) return;
    var sheet = clear($("label-sheet")), type = $("q-type").value, which = $("q-which").value;
    if (!type) { sheet.appendChild(h("p", { cls: "empty", text: "Choose a tagged type to see its labels." })); return; }
    var tags = S.tags.filter(function (t) { return t.type === type && (which === "all" || (which === "in" && t.status === "in") || (which === "new" && t.addedOn === S.today)); });
    if (!tags.length) { sheet.appendChild(h("p", { cls: "empty", text: "No tags match. Register tags under Assets & tags." })); return; }
    tags.forEach(function (t) {
      sheet.appendChild(h("figure", { cls: "label" }, [
        h("img", { src: "api/qr.svg?tag=" + encodeURIComponent(t.key), alt: "QR code for " + t.label, width: "120", height: "120" }),
        h("figcaption", null, [h("span", { cls: "lcode", text: t.label }), h("span", { cls: "lbiz", text: (S.business ? S.business + " · " : "") + "Returnable, please return" })])
      ]));
    });
  }
  $("q-type").addEventListener("change", renderLabels);
  $("q-which").addEventListener("change", renderLabels);
  $("q-print").addEventListener("click", function () { window.print(); });

  // ---------- rules & settings ----------
  function renderRules() {
    var box = clear($("rules"));
    S.rules.forEach(function (r) {
      var card = h("article", { cls: "rule" }, [
        h("h3", null, [r.name, " ", h("span", { cls: "basis " + (r.verified ? "statute" : "convention"), text: r.verified ? "read at source " + r.checked : "no rule carried: check with your accountant" })]),
        h("blockquote", { text: r.text }),
        h("p", { text: r.meaning })
      ]);
      if (r.source) card.appendChild(h("p", { cls: "src" }, ["Source: ", h("a", { href: r.source, rel: "noopener noreferrer", target: "_blank", text: "CBIC tax information portal, CGST Act section 2" })]));
      box.appendChild(card);
    });
    box.appendChild(h("p", { cls: "note", text: "This tool calculates no tax, prints no GST rate and does not decide the time of supply. It never says a deposit is or is not taxable for you. It marks every forfeited deposit so the figure is ready for your accountant. Market: " + S.currency.code + "." }));
  }
  function renderSettings() { $("s-business").value = S.business || ""; }
  $("set-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("api/settings", { business: $("s-business").value, currency: $("s-currency").value }).then(function () {
      flash("Settings saved.", "ok"); refresh();
    }).catch(function (e) { flash("Not saved: " + e.message, "bad"); refresh(); });
  });

  refresh();
})();
