/* Cold Store Occupancy & Rent Manager — the local interface.
 *
 * Every rule lives in the Go package behind /api: capacity checks, rent
 * periods, bill amounts. This file draws the answers and sends what the person
 * typed; it does no money arithmetic of its own. Amounts arrive as integer
 * paise and are only formatted here. Rupee inputs go to the server as the
 * strings that were typed.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * depositor's name is whatever was typed, and goes into the page as text. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function byId(id) { return document.getElementById(id); }

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function td(text, className) { return el("td", className, text); }

  function button(label, onClick, className) {
    var b = el("button", className, label);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function qs(params) {
    var parts = [];
    Object.keys(params).forEach(function (k) {
      if (params[k] === undefined || params[k] === null || params[k] === "") return;
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(params[k]));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* Indian digit grouping of integer paise: 123456789 → "₹12,34,567.89".
     Display only; the server does every sum. */
  function rs(paise) {
    var neg = paise < 0;
    var v = Math.abs(paise);
    var whole = String(Math.floor(v / 100));
    var frac = String(v % 100);
    if (frac.length < 2) frac = "0" + frac;
    if (whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3), parts = [];
      while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
      if (head) parts.unshift(head);
      whole = parts.join(",") + "," + tail;
    }
    return (neg ? "-₹" : "₹") + whole + "." + frac;
  }

  /* paise → the plain rupee string an input field holds: 1250 → "12.50" */
  function plain(paise) {
    var f = String(paise % 100);
    return Math.floor(paise / 100) + "." + (f.length < 2 ? "0" + f : f);
  }

  function num(n) { return Number(n).toLocaleString("en-IN"); }

  /* "2026-03-05" → "05-03-2026" */
  function dmy(iso) {
    if (!iso) return "";
    var p = iso.split("-");
    return p[2] + "-" + p[1] + "-" + p[0];
  }

  function tonnes(kg) {
    var t = Math.round(kg / 100) / 10;
    return t.toLocaleString("en-IN", { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  }

  /* ---------- state ---------- */

  var state = null;

  function asOf() { return byId("asof").value || undefined; }

  function load() {
    return api("GET", "/api/state" + qs({ asOf: asOf() })).then(function (s) {
      state = s;
      if (!byId("asof").value) byId("asof").value = s.asOf;
      render();
      return s;
    }).catch(fail);
  }

  function render() {
    byId("data-file").textContent = state.dataFile;
    byId("data-file-full").textContent = "Your books are stored in " + state.dataFile + ". Back them up by copying that one file.";
    byId("terms-line").textContent = (state.settings.name ? state.settings.name + " — " : "") + state.termsText;
    byId("csv-link").setAttribute("href", "/api/register.csv" + qs({ asOf: asOf() }));
    renderOccupancy();
    renderLots();
    renderChamberSelect();
    renderReleaseSelect();
    renderSettings();
  }

  /* ---------- tabs ---------- */

  function showTab(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-tab") === name ? "true" : "false");
    });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
    flash("");
    if (name === "gate") loadGate();
    if (name === "release") refreshRelease();
  }

  /* ---------- occupancy ---------- */

  function count(n, label, cls) {
    var c = el("div", "c" + (cls ? " " + cls : ""));
    c.appendChild(el("div", "n", n));
    c.appendChild(el("div", "l", label));
    return c;
  }

  function fillBar(permille) {
    var wrap = el("span", "fill");
    var bar = el("span", "bar");
    var step = Math.min(100, Math.round(permille / 50) * 5);
    var i = el("i", "w" + step + (permille >= 1000 ? " full" : permille >= 900 ? " hot" : ""));
    bar.appendChild(i);
    wrap.appendChild(bar);
    wrap.appendChild(document.createTextNode((permille / 10).toFixed(1) + "%"));
    return wrap;
  }

  function renderOccupancy() {
    var st = state.store, counts = byId("store-counts");
    clear(counts);
    counts.appendChild(count(num(st.bags), "Bags in store"));
    counts.appendChild(count((st.permilleFull / 10).toFixed(1) + "%", "Full"));
    counts.appendChild(count(num(st.free), "Bags free", st.free < 0 ? "bad" : ""));
    counts.appendChild(count(num(st.lots.length), "Lots in store"));
    counts.appendChild(count(num(st.owners), "Depositors"));
    counts.appendChild(count(rs(state.totals.accrued), "Rent accrued, unbilled"));
    counts.appendChild(count(rs(state.totals.due), "Due on bills", state.totals.due > 0 ? "bad" : ""));

    var body = byId("chamber-table").tBodies[0];
    clear(body);
    byId("no-chambers").hidden = state.chambers.length > 0;
    state.chambers.forEach(function (c) {
      var tr = el("tr");
      var name = td(c.name);
      if (c.note) name.appendChild(el("span", "sub2", c.note));
      tr.appendChild(name);
      tr.appendChild(td(num(c.capacityBags), "num"));
      tr.appendChild(td(num(c.bags), "num"));
      tr.appendChild(td(num(c.free), "num"));
      var f = td(""); f.appendChild(fillBar(c.permilleFull)); tr.appendChild(f);
      tr.appendChild(td(tonnes(c.kg), "num"));
      tr.appendChild(td(num(c.lots.length), "num"));
      tr.appendChild(td(num(c.owners), "num"));
      body.appendChild(tr);
    });
  }

  /* ---------- lots ---------- */

  function lotMatches(line) {
    var show = byId("lot-show").value;
    if (show === "in" && line.balance <= 0) return false;
    if (show === "due" && line.due <= 0) return false;
    var f = byId("lot-filter").value.trim().toLowerCase();
    if (!f) return true;
    return [line.receipt, line.owner, line.phone, line.commodity, line.variety, line.grade].join(" ").toLowerCase().indexOf(f) >= 0;
  }

  function renderLots() {
    var table = byId("lot-table"), body = table.tBodies[0], foot = table.tFoot;
    clear(body); clear(foot);
    var shown = state.lines.filter(lotMatches);
    if (!shown.length) {
      var tr = el("tr"), cell = td(state.lines.length ? "No lots match." : "No lots yet — book one in.", "empty");
      cell.colSpan = 14; tr.appendChild(cell); body.appendChild(tr);
    }
    var t = { bagsIn: 0, bagsOut: 0, balance: 0 };
    shown.forEach(function (l) {
      t.bagsIn += l.bagsIn; t.bagsOut += l.bagsOut; t.balance += l.balance;
      var tr = el("tr");
      tr.appendChild(td(l.receipt, "mono"));
      var who = td(l.owner); if (l.phone) who.appendChild(el("span", "sub2", l.phone)); tr.appendChild(who);
      var what = td(l.commodity + (l.grade ? " · " + l.grade : ""));
      if (l.variety) what.appendChild(el("span", "sub2", l.variety));
      tr.appendChild(what);
      tr.appendChild(td(l.chamberId, "mono"));
      tr.appendChild(td(dmy(l.inDate), "mono"));
      tr.appendChild(td(num(l.bagsIn), "num"));
      tr.appendChild(td(num(l.bagsOut), "num"));
      tr.appendChild(td(num(l.balance), "num"));
      tr.appendChild(td(rs(l.rate), "num"));
      var acc = td(rs(l.accrued), "num"); if (l.accruedPeriod) acc.appendChild(el("span", "sub2", l.accruedPeriod)); tr.appendChild(acc);
      tr.appendChild(td(rs(l.billed), "num"));
      tr.appendChild(td(rs(l.paid), "num"));
      tr.appendChild(td(rs(l.due), "num" + (l.due > 0 ? " owe" : l.due < 0 ? " neg" : "")));
      var acts = td("", "acts");
      acts.appendChild(button("Receipt", function () { openReceipt(l.receipt); }));
      acts.appendChild(button("Edit", function () { editLot(l.receipt); }));
      acts.appendChild(button("Release / pay", function () { byId("rl-lot").value = l.receipt; showTab("release"); }));
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    // The money totals for the whole store come from the server; the bag
    // totals follow the filter so the row matches what is on screen.
    var ft = el("tr", "total");
    ft.appendChild(td("Shown: " + shown.length + " of " + state.lines.length));
    for (var i = 0; i < 4; i++) ft.appendChild(td(""));
    ft.appendChild(td(num(t.bagsIn), "num"));
    ft.appendChild(td(num(t.bagsOut), "num"));
    ft.appendChild(td(num(t.balance), "num"));
    ft.appendChild(td("Store:", "num"));
    ft.appendChild(td(rs(state.totals.accrued), "num"));
    ft.appendChild(td(rs(state.totals.billed), "num"));
    ft.appendChild(td(rs(state.totals.paid), "num"));
    ft.appendChild(td(rs(state.totals.due), "num"));
    ft.appendChild(td(""));
    foot.appendChild(ft);
  }

  /* ---------- deposit / edit ---------- */

  function renderChamberSelect() {
    var sel = byId("lf-chamber"), keep = sel.value;
    clear(sel);
    state.chambers.forEach(function (c) {
      var o = el("option", null, c.name + " — " + num(c.free) + " bags free");
      o.value = c.id; sel.appendChild(o);
    });
    if (keep) sel.value = keep;
    if (!byId("lf-indate").value) byId("lf-indate").value = state.asOf;
    if (!byId("lf-rate").value && !byId("lf-receipt").value && state.settings.defaultRate) byId("lf-rate").value = plain(state.settings.defaultRate);
  }

  function resetLotForm() {
    byId("lot-form").reset();
    byId("lf-receipt").value = "";
    byId("lf-indate").value = state ? state.asOf : "";
    if (state && state.settings.defaultRate) byId("lf-rate").value = plain(state.settings.defaultRate);
    byId("lot-form-title").textContent = "Book a lot in";
    byId("lf-save").textContent = "Book in and issue receipt";
    byId("lf-cancel").hidden = true;
    byId("lf-delete").hidden = true;
  }

  function editLot(receipt) {
    api("GET", "/api/lot" + qs({ receipt: receipt })).then(function (l) {
      showTab("deposit");
      byId("lf-receipt").value = l.receipt;
      byId("lf-name").value = l.owner.name; byId("lf-phone").value = l.owner.phone; byId("lf-address").value = l.owner.address;
      byId("lf-commodity").value = l.commodity; byId("lf-variety").value = l.variety; byId("lf-grade").value = l.grade;
      byId("lf-chamber").value = l.chamberId; byId("lf-indate").value = l.inDate; byId("lf-marks").value = l.marks;
      byId("lf-bags").value = l.bagsIn; byId("lf-kg").value = l.kgPerBag; byId("lf-rate").value = plain(l.rate);
      byId("lf-note").value = l.note;
      byId("lot-form-title").textContent = "Correct lot " + l.receipt;
      byId("lf-save").textContent = "Save correction";
      byId("lf-cancel").hidden = false;
      byId("lf-delete").hidden = l.exits.length > 0 || l.payments.length > 0;
    }).catch(fail);
  }

  function submitLot(ev) {
    ev.preventDefault();
    var receipt = byId("lf-receipt").value;
    var body = {
      receipt: receipt,
      owner: { name: byId("lf-name").value, phone: byId("lf-phone").value, address: byId("lf-address").value },
      commodity: byId("lf-commodity").value, variety: byId("lf-variety").value, grade: byId("lf-grade").value,
      marks: byId("lf-marks").value, chamberId: byId("lf-chamber").value, inDate: byId("lf-indate").value,
      bagsIn: parseInt(byId("lf-bags").value, 10) || 0, kgPerBag: parseInt(byId("lf-kg").value, 10) || 0,
      rate: byId("lf-rate").value, note: byId("lf-note").value
    };
    api(receipt ? "PUT" : "POST", "/api/lot", body).then(function (l) {
      resetLotForm();
      return load().then(function () {
        flash((receipt ? "Saved lot " : "Booked in lot ") + l.receipt + ".", "ok");
        if (!receipt) openReceipt(l.receipt);
      });
    }).catch(fail);
  }

  function deleteLot() {
    var receipt = byId("lf-receipt").value;
    if (!receipt || !window.confirm("Delete lot " + receipt + "? Its receipt number will not be reused.")) return;
    api("DELETE", "/api/lot" + qs({ receipt: receipt })).then(function () {
      resetLotForm();
      return load().then(function () { flash("Deleted lot " + receipt + ".", "ok"); });
    }).catch(fail);
  }

  /* ---------- release & pay ---------- */

  function renderReleaseSelect() {
    var sel = byId("rl-lot"), keep = sel.value;
    clear(sel);
    var blank = el("option", null, "— choose a lot —"); blank.value = ""; sel.appendChild(blank);
    state.lines.slice().sort(function (a, b) { return a.receipt < b.receipt ? -1 : 1; }).forEach(function (l) {
      var o = el("option", null, l.receipt + " · " + l.owner + " · " + l.commodity + (l.grade ? " " + l.grade : "") + " · " + num(l.balance) + " bags left");
      o.value = l.receipt; sel.appendChild(o);
    });
    sel.value = keep;
    ["rl-date", "py-date"].forEach(function (id) { if (!byId(id).value) byId(id).value = state.asOf; });
  }

  var quoteTimer = null;
  function scheduleQuote() {
    clearTimeout(quoteTimer);
    quoteTimer = setTimeout(quote, 200);
  }

  function quote() {
    var box = byId("rl-quote"), issue = byId("rl-issue");
    clear(box); issue.disabled = true;
    var receipt = byId("rl-lot").value, bags = byId("rl-bags").value;
    if (!receipt || !bags) return;
    api("GET", "/api/quote" + qs({ receipt: receipt, date: byId("rl-date").value, bags: bags })).then(function (e) {
      clear(box);
      var q = el("div", "quote");
      q.appendChild(el("div", "big", rs(e.total)));
      var p = e.period;
      var why = num(e.bags) + " bags × " + rs(e.rate) + " × " + p.label + " = " + rs(e.rent) +
        " (stored " + p.wholeMonths + " months " + p.extraDays + " days" + (p.minApplied ? ", minimum applied" : "") + (p.capApplied ? ", season cap applied" : "") + ")";
      q.appendChild(el("div", "sub", why));
      if (e.handling) q.appendChild(el("div", "sub", "Handling " + rs(e.handling)));
      if (e.tax) q.appendChild(el("div", "sub", "Tax at " + (e.taxBP / 100) + "% " + rs(e.tax)));
      box.appendChild(q);
      issue.disabled = false;
    }).catch(function (err) {
      box.appendChild(el("p", "note", err.message));
    });
  }

  function issueBill() {
    var receipt = byId("rl-lot").value;
    var body = { receipt: receipt, date: byId("rl-date").value, bags: parseInt(byId("rl-bags").value, 10) || 0, note: byId("rl-note").value };
    byId("rl-issue").disabled = true;
    api("POST", "/api/release", body).then(function (e) {
      byId("rl-bags").value = ""; byId("rl-note").value = "";
      clear(byId("rl-quote"));
      return load().then(function () {
        flash("Issued bill " + e.bill + " for " + e.bags + " bags.", "ok");
        loadAccount();
        openBill(receipt, e.bill);
      });
    }).catch(fail);
  }

  function recordPayment() {
    var receipt = byId("rl-lot").value;
    if (!receipt) { fail("Choose a lot first."); return; }
    api("POST", "/api/payment", { receipt: receipt, date: byId("py-date").value, amount: byId("py-amount").value, note: byId("py-note").value })
      .then(function (p) {
        byId("py-amount").value = ""; byId("py-note").value = "";
        return load().then(function () { flash("Recorded " + rs(p.amount) + " against " + receipt + ".", "ok"); loadAccount(); });
      }).catch(fail);
  }

  function refreshRelease() { quote(); loadAccount(); }

  function loadAccount() {
    var box = byId("lot-account"), receipt = byId("rl-lot").value;
    clear(box);
    if (!receipt) { box.appendChild(el("p", "empty", "Choose a lot.")); return; }
    api("GET", "/api/lot" + qs({ receipt: receipt })).then(function (l) {
      clear(box);
      var line = state.lines.filter(function (x) { return x.receipt === receipt; })[0];
      if (line) {
        var counts = el("div", "counts");
        counts.appendChild(count(num(line.balance), "Bags left"));
        counts.appendChild(count(rs(line.billed), "Billed"));
        counts.appendChild(count(rs(line.paid), "Paid"));
        counts.appendChild(count(rs(line.due), line.due < 0 ? "Advance held" : "Due on bills", line.due > 0 ? "bad" : ""));
        counts.appendChild(count(rs(line.accrued), "Accrued on bags left"));
        box.appendChild(counts);
      }
      var wrap = el("div", "tablewrap"), t = el("table", "breakdown board"), head = el("tr");
      ["Bill / payment", "Date", "Bags", "Charged for", "Rent", "Handling", "Tax", "Amount", ""].forEach(function (h, i) {
        head.appendChild(el("th", i >= 2 && i !== 3 && i < 8 ? "num" : null, h));
      });
      var thead = el("thead"); thead.appendChild(head); t.appendChild(thead);
      var body = el("tbody");
      l.exits.forEach(function (e) {
        var tr = el("tr", e.voided ? "void" : null);
        tr.appendChild(td(e.bill + (e.voided ? " (void)" : ""), "mono"));
        tr.appendChild(td(dmy(e.date), "mono"));
        tr.appendChild(td(num(e.bags), "num"));
        tr.appendChild(td(e.period.label));
        tr.appendChild(td(rs(e.rent), "num"));
        tr.appendChild(td(rs(e.handling), "num"));
        tr.appendChild(td(rs(e.tax), "num"));
        tr.appendChild(td(rs(e.total), "num"));
        var acts = td("", "acts");
        acts.appendChild(button("Print", function () { openBill(receipt, e.bill); }));
        if (!e.voided) acts.appendChild(button("Void", function () { voidBill(receipt, e.bill); }, "danger"));
        tr.appendChild(acts);
        body.appendChild(tr);
      });
      l.payments.forEach(function (p) {
        var tr = el("tr");
        tr.appendChild(td("Received" + (p.note ? " — " + p.note : "")));
        tr.appendChild(td(dmy(p.date), "mono"));
        for (var i = 0; i < 5; i++) tr.appendChild(td(""));
        tr.appendChild(td("−" + rs(p.amount), "num neg"));
        tr.appendChild(td(""));
        body.appendChild(tr);
      });
      if (!l.exits.length && !l.payments.length) {
        var tr = el("tr"), c = td("No bills or payments yet.", "empty"); c.colSpan = 9; tr.appendChild(c); body.appendChild(tr);
      }
      t.appendChild(body); wrap.appendChild(t); box.appendChild(wrap);
    }).catch(fail);
  }

  function voidBill(receipt, bill) {
    if (!window.confirm("Void bill " + bill + "? Its bags count as back in store and its number is not reused.")) return;
    api("POST", "/api/void", { receipt: receipt, bill: bill }).then(function () {
      return load().then(function () { flash("Voided " + bill + ".", "ok"); loadAccount(); });
    }).catch(fail);
  }

  /* ---------- gate register ---------- */

  function loadGate() {
    if (!byId("gt-to").value) byId("gt-to").value = state.asOf;
    if (!byId("gt-from").value) byId("gt-from").value = state.asOf.slice(0, 8) + "01";
    api("GET", "/api/movements" + qs({ from: byId("gt-from").value, to: byId("gt-to").value })).then(function (r) {
      var body = byId("gate-table").tBodies[0], counts = byId("gate-counts");
      clear(body); clear(counts);
      var bagsIn = 0, bagsOut = 0;
      r.movements.forEach(function (m) {
        if (m.kind === "in") bagsIn += m.bags; else bagsOut += m.bags;
        var tr = el("tr");
        tr.appendChild(td(dmy(m.date), "mono"));
        var k = td(""); k.appendChild(el("span", "chip " + m.kind, m.kind === "in" ? "IN" : "OUT")); tr.appendChild(k);
        tr.appendChild(td(m.ref, "mono"));
        tr.appendChild(td(m.receipt, "mono"));
        tr.appendChild(td(m.owner));
        tr.appendChild(td(m.commodity + (m.grade ? " · " + m.grade : "")));
        tr.appendChild(td(m.chamberId, "mono"));
        tr.appendChild(td(num(m.bags), "num"));
        tr.appendChild(td(m.kind === "out" ? rs(m.amount) : "", "num"));
        body.appendChild(tr);
      });
      if (!r.movements.length) {
        var tr = el("tr"), c = td("Nothing came in or went out in these dates.", "empty"); c.colSpan = 9; tr.appendChild(c); body.appendChild(tr);
      }
      counts.appendChild(count(num(bagsIn), "Bags in"));
      counts.appendChild(count(num(bagsOut), "Bags out"));
      counts.appendChild(count(num(r.movements.length), "Entries"));
    }).catch(fail);
  }

  /* ---------- settings & chambers ---------- */

  function renderSettings() {
    var s = state.settings, form = byId("settings-form");
    if (form.contains(document.activeElement)) return; // do not clobber typing
    byId("st-name").value = s.name; byId("st-phone").value = s.phone; byId("st-address").value = s.address;
    byId("st-licence").value = s.licenceNo; byId("st-wdra").value = s.wdraNo; byId("st-gstin").value = s.gstin;
    byId("st-rounding").value = s.terms.rounding; byId("st-halfdays").value = s.terms.halfMonthDays;
    byId("st-min").value = s.terms.minMonths; byId("st-max").value = s.terms.maxMonths;
    byId("st-default-rate").value = plain(s.defaultRate); byId("st-handling").value = plain(s.handlingPerBag);
    byId("st-tax").value = plain(s.taxBP);

    var body = byId("chamber-edit-table").tBodies[0];
    clear(body);
    state.chambers.forEach(function (c) {
      var tr = el("tr");
      tr.appendChild(td(c.id, "mono")); tr.appendChild(td(c.name));
      tr.appendChild(td(num(c.capacityBags), "num")); tr.appendChild(td(c.note));
      var acts = td("", "acts");
      acts.appendChild(button("Edit", function () {
        byId("ch-id").value = c.id; byId("ch-name").value = c.name; byId("ch-cap").value = c.capacityBags; byId("ch-note").value = c.note;
        byId("ch-cap").focus();
      }));
      acts.appendChild(button("Delete", function () {
        if (!window.confirm("Delete chamber " + c.id + "?")) return;
        api("DELETE", "/api/chamber" + qs({ id: c.id })).then(function () { return load(); }).then(function () { flash("Deleted chamber " + c.id + ".", "ok"); }).catch(fail);
      }, "danger"));
      tr.appendChild(acts);
      body.appendChild(tr);
    });
  }

  function submitSettings(ev) {
    ev.preventDefault();
    var body = {
      name: byId("st-name").value, phone: byId("st-phone").value, address: byId("st-address").value,
      licenceNo: byId("st-licence").value, wdraNo: byId("st-wdra").value, gstin: byId("st-gstin").value,
      terms: {
        rounding: byId("st-rounding").value, halfMonthDays: parseInt(byId("st-halfdays").value, 10) || 0,
        minMonths: parseInt(byId("st-min").value, 10) || 0, maxMonths: parseInt(byId("st-max").value, 10) || 0
      },
      defaultRate: byId("st-default-rate").value, handlingPerBag: byId("st-handling").value, taxPercent: byId("st-tax").value
    };
    if (document.activeElement) document.activeElement.blur();
    api("PUT", "/api/settings" + qs({ asOf: asOf() }), body).then(function (s) {
      state = s; render(); flash("Saved. " + s.termsText, "ok");
    }).catch(fail);
  }

  function submitChamber(ev) {
    ev.preventDefault();
    var body = { id: byId("ch-id").value, name: byId("ch-name").value, capacityBags: parseInt(byId("ch-cap").value, 10) || 0, note: byId("ch-note").value };
    api("PUT", "/api/chamber", body).then(function (c) {
      byId("chamber-form").reset();
      return load().then(function () { flash("Saved chamber " + c.id + ".", "ok"); });
    }).catch(fail);
  }

  /* ---------- printable receipt and bill ---------- */

  function storeHead(paper, store) {
    paper.appendChild(el("h2", null, store.name || "Cold store (set your name under Store & chambers)"));
    if (store.address) paper.appendChild(el("p", "addr", store.address));
    var ids = [];
    if (store.phone) ids.push("Phone " + store.phone);
    if (store.licenceNo) ids.push("Cold-storage licence " + store.licenceNo);
    if (store.wdraNo) ids.push("WDRA reg. " + store.wdraNo);
    if (store.gstin) ids.push("GSTIN " + store.gstin);
    if (ids.length) paper.appendChild(el("p", "addr", ids.join(" · ")));
  }

  function dl(pairs) {
    var list = el("dl");
    pairs.forEach(function (p) {
      if (p[1] === "" || p[1] === undefined || p[1] === null) return;
      list.appendChild(el("dt", null, p[0]));
      var dd = el("dd", p[2], p[1]);
      list.appendChild(dd);
    });
    return list;
  }

  function showDoc(paper) {
    var body = byId("doc-body");
    clear(body); body.appendChild(paper);
    byId("doc").hidden = false;
    byId("doc-print").focus();
  }

  function openReceipt(receipt) {
    api("GET", "/api/receipt" + qs({ receipt: receipt })).then(function (r) {
      var l = r.lot, paper = el("article", "paper");
      storeHead(paper, r.store);
      var title = el("div", "doctitle");
      title.appendChild(el("span", null, "STORAGE RECEIPT"));
      title.appendChild(el("span", null, "No. " + l.receipt + " · " + dmy(l.inDate)));
      paper.appendChild(title);
      paper.appendChild(dl([
        ["Depositor", l.owner.name], ["Phone", l.owner.phone], ["Address", l.owner.address],
        ["Commodity", l.commodity + (l.variety ? " — " + l.variety : "")], ["Grade", l.grade],
        ["Bags received", num(l.bagsIn) + " bags"],
        ["Nominal weight", l.kgPerBag ? num(l.kgPerBag) + " kg a bag · " + num(r.totalKg) + " kg in all" : ""],
        ["Bag marks", l.marks], ["Chamber", r.chamberName + " (" + l.chamberId + ")"],
        ["Rent", rs(l.rate) + " per bag per month"], ["Note", l.note]
      ]));
      paper.appendChild(el("p", "terms", r.termsText + " Bags are released against this receipt; rent and charges are settled on the exit bill."));
      paper.appendChild(el("p", "small", "This is the store's own receipt for goods deposited. It is not a negotiable warehouse receipt under the Warehousing (Development and Regulation) Act, 2007. Weight is as declared at deposit, not a certified weighment."));
      var sign = el("div", "sign");
      sign.appendChild(el("span", null, "Depositor")); sign.appendChild(el("span", null, "For the cold store"));
      paper.appendChild(sign);
      showDoc(paper);
    }).catch(fail);
  }

  function openBill(receipt, billNo) {
    api("GET", "/api/bill" + qs({ receipt: receipt, bill: billNo })).then(function (b) {
      var l = b.lot, e = b.exit, p = e.period, paper = el("article", "paper");
      storeHead(paper, b.store);
      var title = el("div", "doctitle");
      title.appendChild(el("span", null, e.voided ? "EXIT BILL — VOID" : "EXIT BILL"));
      title.appendChild(el("span", null, "No. " + e.bill + " · " + dmy(e.date)));
      paper.appendChild(title);
      paper.appendChild(dl([
        ["Depositor", l.owner.name], ["Against receipt", l.receipt + " of " + dmy(l.inDate)],
        ["Commodity", l.commodity + (l.grade ? " · " + l.grade : "") + (l.variety ? " — " + l.variety : "")],
        ["Bags released", num(e.bags) + " bags from " + b.chamberName],
        ["Bags left in store", num(b.bagsLeft) + " bags"],
        ["Stored", p.wholeMonths + " months " + p.extraDays + " days (" + dmy(l.inDate) + " to " + dmy(e.date) + ")"],
        ["Charged for", p.label + (p.minApplied ? " (minimum)" : "") + (p.capApplied ? " (season cap)" : "")],
        ["Rent", num(e.bags) + " × " + rs(e.rate) + " × " + p.label + " = " + rs(e.rent)],
        ["Handling", e.handling ? rs(e.handling) : ""],
        ["Tax", e.tax ? rs(e.tax) + " at " + (e.taxBP / 100) + "%" : ""],
        ["Bill total", rs(e.total), "grand"],
        ["Note", e.note]
      ]));
      paper.appendChild(el("h3", null, "Lot account on " + dmy(e.date)));
      paper.appendChild(dl([
        ["Billed to date", rs(b.billed)], ["Received to date", rs(b.paid)],
        [b.due < 0 ? "Advance held" : "Balance due", rs(Math.abs(b.due)), "grand"]
      ]));
      paper.appendChild(el("p", "terms", b.termsText));
      var sign = el("div", "sign");
      sign.appendChild(el("span", null, "Received the bags — depositor")); sign.appendChild(el("span", null, "For the cold store"));
      paper.appendChild(sign);
      showDoc(paper);
    }).catch(fail);
  }

  /* ---------- wire up ---------- */

  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { showTab(b.getAttribute("data-tab")); });
  });
  byId("asof").addEventListener("change", function () {
    // New entries default to the day being looked at.
    var d = byId("asof").value;
    ["lf-indate", "rl-date", "py-date", "gt-to"].forEach(function (id) { byId(id).value = d; });
    byId("gt-from").value = "";
    load().then(function () { refreshRelease(); });
  });
  byId("lot-filter").addEventListener("input", renderLots);
  byId("lot-show").addEventListener("change", renderLots);
  byId("lot-form").addEventListener("submit", submitLot);
  byId("lf-cancel").addEventListener("click", resetLotForm);
  byId("lf-delete").addEventListener("click", deleteLot);
  ["rl-lot", "rl-date", "rl-bags"].forEach(function (id) { byId(id).addEventListener("input", scheduleQuote); });
  byId("rl-lot").addEventListener("change", loadAccount);
  byId("rl-issue").addEventListener("click", issueBill);
  byId("py-save").addEventListener("click", recordPayment);
  byId("gt-from").addEventListener("change", loadGate);
  byId("gt-to").addEventListener("change", loadGate);
  byId("gt-print").addEventListener("click", function () { window.print(); });
  byId("settings-form").addEventListener("submit", submitSettings);
  byId("chamber-form").addEventListener("submit", submitChamber);
  byId("doc-close").addEventListener("click", function () { byId("doc").hidden = true; });
  byId("doc-print").addEventListener("click", function () {
    document.body.classList.add("printing-doc");
    window.print();
  });
  window.addEventListener("afterprint", function () { document.body.classList.remove("printing-doc"); });
  document.addEventListener("keydown", function (ev) { if (ev.key === "Escape") byId("doc").hidden = true; });

  load();
})();
