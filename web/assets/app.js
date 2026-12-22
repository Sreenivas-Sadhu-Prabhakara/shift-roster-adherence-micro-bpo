/* Shift Roster & Adherence — the local interface.
 *
 * Every figure on this page comes from the Go binary serving it: nothing is
 * calculated here, because the arithmetic that matters — overnight shifts,
 * client clock changes, the night window, the overtime split — is tested there
 * and must have exactly one implementation. This file fetches, renders and
 * posts back.
 *
 * It makes no request to anywhere but its own origin.
 */
(function () {
  "use strict";

  var state = null;       // /api/state
  var editingShift = null; // the shift being changed, if any
  var payRows = [];

  /* ---------- small helpers ---------- */

  function $(id) { return document.getElementById(id); }

  function el(tag, cls, text) {
    var node = document.createElement(tag);
    if (cls) node.className = cls;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function flash(message, level) {
    var box = $("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function hours(minutes) {
    if (minutes === 0) return "0m";
    var sign = minutes < 0 ? "-" : "";
    var m = Math.abs(minutes);
    var h = Math.floor(m / 60), rest = m % 60;
    if (h === 0) return sign + rest + "m";
    if (rest === 0) return sign + h + "h";
    return sign + h + "h " + rest + "m";
  }

  function pct(bp) {
    if (bp === null || bp === undefined) return "—";
    return (bp / 100).toFixed(bp % 100 === 0 ? 0 : 2) + "%";
  }

  function peso(centavos) {
    var sign = centavos < 0 ? "-" : "";
    var v = Math.abs(centavos);
    var whole = Math.floor(v / 100).toString().replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    return sign + "₱" + whole + "." + String(v % 100).padStart(2, "0");
  }

  // A proportion as one of the eleven width classes, so the page needs no
  // inline style and its content policy stays strict.
  function widthClass(bp) {
    var step = Math.round(Math.max(0, Math.min(10000, bp)) / 1000) * 10;
    return "w" + step;
  }

  function meter(bp, grade, measured) {
    var wrap = el("span", "meter " + (grade === "good" ? "green" : grade === "near" ? "amber" : grade === "bad" ? "red" : ""));
    var bar = el("span", "bar");
    bar.appendChild(el("i", widthClass(measured ? bp : 0)));
    wrap.appendChild(bar);
    wrap.appendChild(el("span", null, measured ? pct(bp) : "—"));
    return wrap;
  }

  function chip(text, colour) { return el("span", "chip " + (colour || "grey"), text); }

  function cell(row, text, cls) {
    var td = el("td", cls, text);
    row.appendChild(td);
    return td;
  }

  // The instants the API returns are whole minutes since the Unix epoch. They
  // are rendered here in the browser's own zone only where that is also the
  // agents' zone; everywhere a zone matters the server sends the formatted
  // string, because the browser's zone is not necessarily the shop's.
  function stampLocal(minute, zone) {
    if (!minute) return "";
    try {
      return new Date(minute * 60000).toLocaleString(undefined, {
        timeZone: zone || undefined, year: "numeric", month: "2-digit", day: "2-digit",
        hour: "2-digit", minute: "2-digit", hour12: false
      }).replace(",", "");
    } catch (e) {
      return new Date(minute * 60000).toISOString().slice(0, 16).replace("T", " ");
    }
  }

  function clockLocal(minute, zone) {
    if (!minute) return "";
    try {
      return new Date(minute * 60000).toLocaleTimeString(undefined, {
        timeZone: zone || undefined, hour: "2-digit", minute: "2-digit", hour12: false
      });
    } catch (e) {
      return new Date(minute * 60000).toISOString().slice(11, 16);
    }
  }

  function dateLocal(minute, zone) {
    if (!minute) return "";
    try {
      var parts = new Date(minute * 60000).toLocaleDateString("en-CA", { timeZone: zone || undefined });
      return parts;
    } catch (e) {
      return new Date(minute * 60000).toISOString().slice(0, 10);
    }
  }

  /* ---------- the API ---------- */

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined && body !== null) {
      if (typeof body === "string") {
        options.headers["Content-Type"] = "text/csv";
        options.body = body;
      } else {
        options.headers["Content-Type"] = "application/json";
        options.body = JSON.stringify(body);
      }
    }
    return fetch(path, options).then(function (response) {
      return response.text().then(function (text) {
        var payload = null;
        try { payload = text ? JSON.parse(text) : null; } catch (e) { payload = null; }
        if (!response.ok) {
          throw new Error(payload && payload.error ? payload.error : "the request failed (" + response.status + ")");
        }
        return payload;
      });
    });
  }

  function query() {
    var parts = [];
    if ($("f-from").value) parts.push("from=" + encodeURIComponent($("f-from").value));
    if ($("f-to").value) parts.push("to=" + encodeURIComponent($("f-to").value));
    if ($("f-agent").value) parts.push("agent=" + encodeURIComponent($("f-agent").value));
    if ($("f-client").value) parts.push("client=" + encodeURIComponent($("f-client").value));
    return parts.length ? "?" + parts.join("&") : "";
  }

  /* ---------- dropdowns ---------- */

  function fillSelect(select, items, blankLabel, selected) {
    var keep = selected !== undefined ? selected : select.value;
    clear(select);
    if (blankLabel !== null) {
      select.appendChild(new Option(blankLabel, ""));
    }
    items.forEach(function (item) {
      select.appendChild(new Option(item.label, item.value));
    });
    select.value = keep || "";
    if (select.value !== (keep || "")) select.value = "";
  }

  function refreshSelects() {
    var agents = state.agents.map(function (a) { return { value: a.id, label: a.name + " (" + a.id + ")" }; });
    var clients = state.clients.map(function (c) { return { value: c.id, label: c.name + " (" + c.id + ")" }; });
    var zones = state.zones.map(function (z) { return { value: z, label: z }; });

    fillSelect($("f-agent"), agents, "Everyone");
    fillSelect($("f-client"), clients, "Every client");
    fillSelect($("s-agent"), agents, null);
    fillSelect($("s-client"), clients, "No client");
    fillSelect($("s-zone"), zones, null);
    fillSelect($("c-agent"), agents, null);
    fillSelect($("cl-zone"), zones, null);
    fillSelect($("p-zone"), zones, null, state.policy.homeZone);
  }

  /* ---------- today ---------- */

  function renderToday() {
    var body = $("today-table").querySelector("tbody");
    var zone = state.policy.homeZone;
    return api("GET", "/api/adherence" + query()).then(function (data) {
      clear(body);
      var counts = { on: 0, inSeat: 0, late: 0, absent: 0 };
      data.rows.forEach(function (row) {
        var started = !row.notStarted;
        var finished = row.window.to <= state.now;
        if (started && !finished) counts.on++;
        if (started && row.firstLogin && !row.absent) counts.inSeat++;
        if (started && !row.onTime && !row.absent) counts.late++;
        if (finished && row.absent) counts.absent++;

        var tr = el("tr");
        if (started && !finished) tr.className = "now";
        else if (finished && row.absent) tr.className = "gone";
        else if (!started) tr.className = "dim";

        var td = el("td");
        if (!started) td.appendChild(chip("rostered", "grey"));
        else if (row.absent) td.appendChild(chip(finished ? "did not turn up" : "not in yet", "red"));
        else if (row.openSession) td.appendChild(chip("in seat", "green"));
        else if (finished) td.appendChild(chip("done", row.grade === "good" ? "green" : row.grade === "near" ? "amber" : "red"));
        else td.appendChild(chip("logged out", "amber"));
        tr.appendChild(td);

        cell(tr, row.agentId);
        cell(tr, row.clientId || "—");
        cell(tr, row.home, "mono");
        cell(tr, row.shift + "  " + row.zone, "mono");

        var measure = el("td", "num");
        measure.appendChild(meter(row.adherenceBp, row.grade, row.scheduledMinutes > 0));
        tr.appendChild(measure);

        var acts = el("td", "acts");
        ["login", "break-start", "break-end", "logout"].forEach(function (kind) {
          var button = el("button", null, kind === "login" ? "In" : kind === "logout" ? "Out" : kind === "break-start" ? "Break" : "Back");
          button.addEventListener("click", function () { record({ kind: kind, agentId: row.agentId, source: "captain" }); });
          acts.appendChild(button);
        });
        tr.appendChild(acts);
        body.appendChild(tr);
      });

      $("today-empty").hidden = data.rows.length > 0;
      var strip = $("today-counts");
      clear(strip);
      [["On shift now", counts.on, "green"], ["Logged in", counts.inSeat, ""],
       ["Late", counts.late, "amber"], ["No-shows", counts.absent, "red"],
       ["Adherence", pct(data.summary.adherenceBp), data.summary.grade === "good" ? "green" : data.summary.grade === "bad" ? "red" : "amber"]
      ].forEach(function (c) {
        var box = el("div", "c " + (c[2] || "grey"));
        box.appendChild(el("div", "n", c[1]));
        box.appendChild(el("div", "l", c[0]));
        strip.appendChild(box);
      });
      void zone;
    });
  }

  /* ---------- roster ---------- */

  function renderRoster() {
    var body = $("roster-table").querySelector("tbody");
    return api("GET", "/api/roster" + query()).then(function (data) {
      clear(body);
      data.rows.forEach(function (row) {
        var shift = row.shift;
        var tr = el("tr");
        if (!shift.published) tr.className = "dim";
        cell(tr, shift.date, "mono");
        cell(tr, shift.agentId);
        cell(tr, shift.clientId || "—");

        var sold = cell(tr, shift.start + "–" + endClock(shift), "mono");
        sold.appendChild(el("span", "sub2", shift.zone));

        var home = cell(tr, row.homeStart + "–" + row.homeEnd, "mono");
        home.appendChild(el("span", "sub2",
          row.homeStartDate + (row.homeEndDate !== row.homeStartDate ? " → " + row.homeEndDate : "")));

        cell(tr, hours(row.shift.minutes - unpaidBreaks(shift)), "num");

        var breaks = (shift.breaks || []).map(function (b) {
          return hours(b.minutes) + (b.paid ? " paid" : "") + " @ " + hours(b.afterMinutes);
        }).join(", ");
        cell(tr, breaks || "none");

        var day = el("td");
        if (shift.holiday === "regular") day.appendChild(chip("regular holiday", "amber"));
        else if (shift.holiday === "special") day.appendChild(chip("special day", "amber"));
        if (shift.restDay) day.appendChild(chip("rest day", "amber"));
        else if (!shift.holiday) day.appendChild(chip("ordinary", "grey"));
        if (row.warning) day.appendChild(chip("clocks: " + row.warning, "red"));
        tr.appendChild(day);

        var acts = el("td", "acts");
        var edit = el("button", null, "Change");
        edit.addEventListener("click", function () { loadShiftIntoForm(shift); });
        acts.appendChild(edit);
        var remove = el("button", "danger", "Remove");
        remove.addEventListener("click", function () { removeShift(shift.id); });
        acts.appendChild(remove);
        tr.appendChild(acts);

        body.appendChild(tr);
        if (row.warnNote) {
          var note = el("tr");
          var wide = el("td", null, row.warnNote);
          wide.colSpan = 9;
          note.className = "dim";
          note.appendChild(wide);
          body.appendChild(note);
        }
      });
      $("roster-empty").hidden = data.rows.length > 0;

      var warnings = $("rest-warnings");
      clear(warnings);
      data.restWarnings.forEach(function (w) {
        var box = el("div", "warnbox");
        var strong = el("strong", null, (w.name || w.agentId) + ": " + w.days + " shifts in a row");
        box.appendChild(strong);
        box.appendChild(document.createTextNode(" from " + w.from + " to " + w.to + "."));
        box.appendChild(el("span", "cite", w.note));
        warnings.appendChild(box);
      });
    });
  }

  function endClock(shift) {
    var total = minutesOfClock(shift.start) + shift.minutes;
    var end = ((total % 1440) + 1440) % 1440;
    return String(Math.floor(end / 60)).padStart(2, "0") + ":" + String(end % 60).padStart(2, "0");
  }

  function minutesOfClock(text) {
    var parts = String(text).split(":");
    return (parseInt(parts[0], 10) || 0) * 60 + (parseInt(parts[1], 10) || 0);
  }

  function unpaidBreaks(shift) {
    return (shift.breaks || []).reduce(function (sum, b) { return b.paid ? sum : sum + b.minutes; }, 0);
  }

  function loadShiftIntoForm(shift) {
    editingShift = shift;
    $("s-agent").value = shift.agentId;
    $("s-client").value = shift.clientId || "";
    $("s-zone").value = shift.zone;
    $("s-date").value = shift.date;
    $("s-start").value = shift.start;
    $("s-minutes").value = shift.minutes;
    var unpaid = (shift.breaks || []).filter(function (b) { return !b.paid; })[0];
    $("s-break").value = unpaid ? unpaid.minutes : 0;
    $("s-break-after").value = unpaid ? unpaid.afterMinutes : Math.floor(shift.minutes / 2);
    $("s-holiday").value = shift.holiday || "";
    $("s-restday").checked = !!shift.restDay;
    $("s-published").checked = !!shift.published;
    $("s-note").value = shift.note || "";
    $("s-editing").textContent = "changing " + shift.id;
    flash("Editing " + shift.id + ". Save to replace it, or clear the form to leave it alone.", "ok");
    window.scrollTo({ top: document.body.scrollHeight, behavior: "smooth" });
  }

  /* The kind of day belongs to the date, and the rest day to the agent and the
     date, so neither may outlive a change to them. */
  function dayChanged(event) {
    if (event.target.id === "s-date") $("s-holiday").value = "";
    var agent = state.agents.filter(function (a) { return a.id === $("s-agent").value; })[0];
    var known = agent && agent.restDay !== null && agent.restDay !== undefined && $("s-date").value;
    $("s-restday").checked = !!known && new Date($("s-date").value + "T00:00:00Z").getUTCDay() === agent.restDay;
  }

  function clearShiftForm() {
    editingShift = null;
    $("s-editing").textContent = "";
    $("s-note").value = "";
    flash("");
  }

  function saveShift() {
    var breakMinutes = parseInt($("s-break").value, 10) || 0;
    var breaks = [];
    if (breakMinutes > 0) {
      breaks.push({
        label: "Meal break",
        afterMinutes: parseInt($("s-break-after").value, 10) || 0,
        minutes: breakMinutes,
        paid: false
      });
    }
    var payload = {
      id: editingShift ? editingShift.id : "",
      agentId: $("s-agent").value,
      clientId: $("s-client").value,
      date: $("s-date").value,
      start: $("s-start").value,
      minutes: parseInt($("s-minutes").value, 10) || 0,
      zone: $("s-zone").value,
      breaks: breaks,
      restDay: $("s-restday").checked,
      holiday: $("s-holiday").value,
      published: $("s-published").checked,
      note: $("s-note").value
    };
    api("PUT", "/api/shift", payload).then(function (saved) {
      clearShiftForm();
      flash("Saved " + saved.id + ".", "ok");
      return reload();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function removeShift(id) {
    api("DELETE", "/api/shift?id=" + encodeURIComponent(id)).then(function () {
      flash("Removed " + id + ".", "ok");
      return reload();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  /* ---------- adherence ---------- */

  function renderAdherence() {
    var body = $("adherence-table").querySelector("tbody");
    return api("GET", "/api/adherence" + query()).then(function (data) {
      clear(body);
      data.rows.forEach(function (row) {
        var tr = el("tr");
        if (row.absent) tr.className = "gone";

        var grade = el("td");
        grade.appendChild(chip(
          row.notStarted ? "not started" : row.grade === "good" ? "on plan" : row.grade === "near" ? "near" : row.grade === "bad" ? "off plan" : "—",
          row.grade === "good" ? "green" : row.grade === "near" ? "amber" : row.grade === "bad" ? "red" : "grey"));
        tr.appendChild(grade);

        cell(tr, row.date, "mono");
        cell(tr, row.agentId);
        var shift = cell(tr, row.shift, "mono");
        shift.appendChild(el("span", "sub2", row.zone));
        cell(tr, hours(row.scheduledMinutes), "num");
        var seat = cell(tr, hours(row.inSeatMinutes), "num");
        if (!row.notStarted) seat.appendChild(el("span", "sub2", "conformance " + pct(row.conformanceBp)));

        var measure = el("td", "num");
        measure.appendChild(meter(row.adherenceBp, row.grade, row.scheduledMinutes > 0));
        tr.appendChild(measure);

        var gap = [];
        if (row.notStarted) gap.push("not started yet");
        if (row.absentMinutes) gap.push("absent " + hours(row.absentMinutes));
        if (row.lateMinutes) gap.push("late " + hours(row.lateMinutes));
        if (row.awayMinutes) gap.push("away " + hours(row.awayMinutes));
        if (row.earlyOutMinutes) gap.push("left early " + hours(row.earlyOutMinutes));
        if (row.extraMinutes) gap.push("extra " + hours(row.extraMinutes) + " outside the roster");
        cell(tr, gap.length ? gap.join(" · ") : "none");

        var flags = el("td");
        if (row.openSession) flags.appendChild(chip("never logged out", "amber"));
        if (row.backdated) flags.appendChild(chip(row.backdated + " back-dated", "amber"));
        if (row.clockWarning) flags.appendChild(chip("clocks: " + row.clockWarning, "red"));
        (row.problems || []).forEach(function (p) { flags.appendChild(chip(p.what.split(";")[0], "amber")); });
        tr.appendChild(flags);

        body.appendChild(tr);
      });
      $("adherence-empty").hidden = data.rows.length > 0;

      var s = data.summary;
      var strip = $("adherence-counts");
      clear(strip);
      [["Shifts", s.shifts, "grey"], ["Rostered", hours(s.scheduledMinutes), "grey"],
       ["Adherence", pct(s.adherenceBp), s.grade === "good" ? "green" : s.grade === "bad" ? "red" : "amber"],
       ["Shrinkage", hours(s.shrinkageMinutes), s.shrinkageMinutes ? "amber" : "green"],
       ["No-shows", s.absences, s.absences ? "red" : "green"],
       ["Late", s.lateShifts, s.lateShifts ? "amber" : "green"]
      ].forEach(function (c) {
        var box = el("div", "c " + c[2]);
        box.appendChild(el("div", "n", c[1]));
        box.appendChild(el("div", "l", c[0]));
        strip.appendChild(box);
      });
    }).then(renderIntervals);
  }

  function renderIntervals() {
    var body = $("interval-table").querySelector("tbody");
    return api("GET", "/api/intervals" + query()).then(function (data) {
      clear(body);
      data.rows.forEach(function (row) {
        if (!row.scheduledMinutes && !row.inSeatMinutes) return;
        var tr = el("tr");
        cell(tr, dateLocal(row.from, data.zone), "mono");
        cell(tr, clockLocal(row.from, data.zone) + "–" + clockLocal(row.to, data.zone), "mono");
        cell(tr, row.heads, "num");
        cell(tr, row.inSeatHeads, "num");
        var measure = el("td", "num");
        measure.appendChild(meter(row.adherenceBp, row.grade, row.scheduledMinutes > 0));
        tr.appendChild(measure);
        cell(tr, hours(row.scheduledMinutes - row.adheredMinutes) + " short");
        body.appendChild(tr);
      });
    });
  }

  /* ---------- coverage ---------- */

  function renderCoverage() {
    var body = $("coverage-table").querySelector("tbody");
    var verdict = $("coverage-verdict");
    clear(body);
    clear(verdict);
    if (!$("f-client").value || !$("f-from").value || !$("f-to").value) {
      $("coverage-empty").hidden = false;
      return Promise.resolve();
    }
    return api("GET", "/api/coverage" + query()).then(function (data) {
      $("coverage-empty").hidden = data.rows.length > 0;
      var box = el("div", "verdict " + (data.gaps ? "no" : data.short ? "unknown" : "yes"));
      box.appendChild(el("div", "k", "Cover sold to " + data.clientId + ", read in " + data.zone));
      box.appendChild(el("div", "v", data.gaps
        ? hours(data.gaps * state.policy.intervalMinutes) + " with nobody rostered at all"
        : data.short
          ? hours(data.short * state.policy.intervalMinutes) + " short of the heads sold"
          : "Every interval is covered"));
      box.appendChild(el("div", "sub", data.rows.length + " intervals checked."));
      verdict.appendChild(box);

      data.rows.forEach(function (row) {
        var tr = el("tr");
        if (row.uncovered) tr.className = "gone";
        cell(tr, dateLocal(row.from, data.zone) + " " + clockLocal(row.from, data.zone) + "–" + clockLocal(row.to, data.zone), "mono");
        cell(tr, dateLocal(row.from, state.policy.homeZone) + " " + clockLocal(row.from, state.policy.homeZone), "mono");
        cell(tr, row.required, "num");
        cell(tr, row.rostered, "num");
        cell(tr, row.inSeat, "num");
        var statusCell = el("td");
        if (row.uncovered) statusCell.appendChild(chip("nobody rostered", "red"));
        else if (row.short) statusCell.appendChild(chip(row.short + " short", "amber"));
        else if (row.inSeat < row.required) statusCell.appendChild(chip("rostered, not in seat", "amber"));
        else statusCell.appendChild(chip("covered", "green"));
        tr.appendChild(statusCell);
        body.appendChild(tr);
      });
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  /* ---------- night differential and overtime ---------- */

  function renderPay() {
    var body = $("pay-table").querySelector("tbody");
    var names = Array.from($("pay-table").querySelectorAll("th"), function (th) { return th.textContent; });
    return api("GET", "/api/pay" + query()).then(function (data) {
      payRows = data.rows;
      clear(body);
      clear($("pay-detail"));
      data.rows.forEach(function (row, index) {
        if (!row.payableMinutes) return;
        var tr = el("tr");
        cell(tr, row.date, "mono");
        cell(tr, row.agentId);
        cell(tr, row.dayKind);
        cell(tr, hours(row.payableMinutes), "num");
        cell(tr, hours(row.ordinaryMinutes), "num");
        cell(tr, hours(row.overtimeMinutes), "num");
        cell(tr, hours(row.nightMinutes), "num");
        cell(tr, hours(row.nightOvertimeMinutes), "num");
        var amount = el("td", "num", row.priced ? peso(row.total) : "no rate on file");
        tr.appendChild(amount);
        names.forEach(function (name, i) { tr.children[i].setAttribute("data-label", name); });
        tr.addEventListener("click", function () {
          showPayDetail(index);
          $("pay-detail").scrollIntoView({ block: "center" });
        });
        body.appendChild(tr);
      });
      $("pay-empty").hidden = data.rows.some(function (r) { return r.payableMinutes > 0; });

      var t = data.totals;
      $("pay-outdated").hidden = !t.outOfDate;
      $("pay-outdated").textContent = t.outOfDate + " shift(s) below fell on a holiday or special day that was also the rest day, " +
        "and are priced without the higher rate for that. The total is too low.";
      var strip = $("pay-counts");
      clear(strip);
      [["Hours worked", hours(t.payableMinutes), "grey"], ["Ordinary", hours(t.ordinaryMinutes), "grey"],
       ["Overtime", hours(t.overtimeMinutes), t.overtimeMinutes ? "amber" : "grey"],
       ["Night hours", hours(t.nightMinutes), "green"],
       ["Indicative total", peso(t.total), "green"],
       ["Unpriced shifts", t.unpriced, t.unpriced ? "amber" : "grey"]
      ].forEach(function (c) {
        var box = el("div", "c " + c[2]);
        box.appendChild(el("div", "n", c[1]));
        box.appendChild(el("div", "l", c[0]));
        strip.appendChild(box);
      });
    });
  }

  function showPayDetail(index) {
    var row = payRows[index];
    var holder = $("pay-detail");
    clear(holder);
    if (!row || !row.lines || !row.lines.length) return;
    var sheet = el("div", "sheet");
    sheet.appendChild(el("h3", null, row.agentId + " · " + row.date + " · " + row.dayKind));
    sheet.appendChild(el("p", "where2", hours(row.payableMinutes) + " worked, of which " +
      hours(row.nightMinutes) + " inside the night window."));
    var table = el("table", "breakdown");
    var head = el("tr");
    ["Component", "Minutes", "Rate", "Amount"].forEach(function (h) { head.appendChild(el("th", null, h)); });
    table.appendChild(head);
    row.lines.forEach(function (line) {
      var tr = el("tr");
      var what = cell(tr, line.label);
      what.appendChild(el("span", "cite2", line.basis));
      cell(tr, hours(line.minutes), "num");
      cell(tr, pct(line.rateBp) + " of the rate", "num");
      cell(tr, line.priced ? peso(line.amount) : "—", "num");
      table.appendChild(tr);
    });
    sheet.appendChild(table);
    holder.appendChild(sheet);
  }

  /* ---------- the attendance log ---------- */

  function renderLog() {
    var body = $("log-table").querySelector("tbody");
    var path = "/api/log?limit=200" + ($("f-agent").value ? "&agent=" + encodeURIComponent($("f-agent").value) : "");
    return api("GET", path).then(function (data) {
      clear(body);
      data.rows.forEach(function (row) {
        var tr = el("tr");
        if (row.supersededBy) tr.className = "dim";
        cell(tr, row.seq, "num");
        cell(tr, row.agentId);
        cell(tr, row.kind);
        cell(tr, row.kind === "void" ? "—" : stampLocal(row.at, data.zone), "mono");
        cell(tr, stampLocal(row.recordedAt, data.zone), "mono");

        var mark = el("td");
        mark.appendChild(chip(row.source || "unknown", "grey"));
        if (row.backdated) mark.appendChild(chip("back-dated " + hours(row.lagMinutes), "amber"));
        if (row.supersedes) mark.appendChild(chip("corrects #" + row.supersedes, "amber"));
        if (row.supersededBy) mark.appendChild(chip("corrected by #" + row.supersededBy, "red"));
        tr.appendChild(mark);

        cell(tr, row.reason || "");

        var acts = el("td", "acts");
        if (!row.supersededBy && row.kind !== "void") {
          var fix = el("button", null, "Correct");
          fix.addEventListener("click", function () { startCorrection(row); });
          acts.appendChild(fix);
          var withdraw = el("button", "danger", "Withdraw");
          withdraw.addEventListener("click", function () { withdrawEntry(row); });
          acts.appendChild(withdraw);
        }
        tr.appendChild(acts);
        body.appendChild(tr);
      });
      $("log-empty").hidden = data.rows.length > 0;
    });
  }

  function startCorrection(row) {
    $("c-agent").value = row.agentId;
    $("c-kind").value = row.kind;
    $("c-supersedes").value = "#" + row.seq + " — " + row.kind + " at " + stampLocal(row.at, state.policy.homeZone);
    $("c-supersedes-field").hidden = false;
    $("c-cancel").hidden = false;
    $("c-save").textContent = "Record the correction";
    $("c-supersedes").setAttribute("data-seq", String(row.seq));
    flash("Correcting entry #" + row.seq + ". The original stays in the record; give the time it should have been and a reason.", "ok");
  }

  function cancelCorrection() {
    $("c-supersedes").value = "";
    $("c-supersedes").removeAttribute("data-seq");
    $("c-supersedes-field").hidden = true;
    $("c-cancel").hidden = true;
    $("c-save").textContent = "Record it";
    flash("");
  }

  function withdrawEntry(row) {
    var reason = window.prompt("Withdrawing entry #" + row.seq + " leaves it in the record, marked. Why is it wrong?");
    if (!reason) return;
    record({ kind: "void", agentId: row.agentId, supersedes: row.seq, reason: reason, source: $("c-source").value });
  }

  function recordFromForm() {
    var seq = $("c-supersedes").getAttribute("data-seq");
    record({
      kind: $("c-kind").value,
      agentId: $("c-agent").value,
      at: $("c-at").value,
      source: $("c-source").value,
      reason: $("c-reason").value,
      supersedes: seq ? parseInt(seq, 10) : 0
    });
  }

  function record(entry) {
    api("POST", "/api/clocking", entry).then(function (saved) {
      cancelCorrection();
      $("c-reason").value = "";
      $("c-at").value = "";
      flash("Recorded entry #" + saved.seq + (saved.backdated ? ", marked as back-dated by " + hours(saved.lagMinutes) + "." : "."), "ok");
      return reload();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  /* ---------- agents and clients ---------- */

  function renderPeople() {
    var agents = $("agent-table").querySelector("tbody");
    clear(agents);
    state.agents.forEach(function (a) {
      var tr = el("tr");
      cell(tr, a.id, "mono");
      cell(tr, a.name);
      cell(tr, a.team || "—");
      cell(tr, a.rate && a.rate.amount ? peso(a.rate.amount) + " / " + (a.rate.basis === "hourly" ? "hour" : "day") : "not set", "num");
      cell(tr, a.rate && a.rate.amount ? peso(hourlyOf(a.rate)) : "—", "num");
      var acts = el("td", "acts");
      var edit = el("button", null, "Change");
      edit.addEventListener("click", function () {
        $("a-id").value = a.id;
        $("a-name").value = a.name;
        $("a-team").value = a.team || "";
        $("a-basis").value = (a.rate && a.rate.basis) || "daily";
        $("a-rate").value = a.rate && a.rate.amount ? (a.rate.amount / 100).toFixed(2) : "";
        $("a-restday").value = a.restDay === null || a.restDay === undefined ? "" : String(a.restDay);
      });
      acts.appendChild(edit);
      var remove = el("button", "danger", "Remove");
      remove.addEventListener("click", function () {
        api("DELETE", "/api/agent?id=" + encodeURIComponent(a.id))
          .then(function () { flash("Removed " + a.id + ". Their attendance entries stay in the record.", "ok"); return reload(); })
          .catch(function (err) { flash(err.message, "bad"); });
      });
      acts.appendChild(remove);
      tr.appendChild(acts);
      agents.appendChild(tr);
    });
    $("agent-empty").hidden = state.agents.length > 0;

    var clients = $("client-table").querySelector("tbody");
    clear(clients);
    state.clients.forEach(function (c) {
      var tr = el("tr");
      cell(tr, c.id, "mono");
      cell(tr, c.name);
      cell(tr, c.zone, "mono");
      cell(tr, c.cover.start === c.cover.end ? "round the clock" : c.cover.start + "–" + c.cover.end, "mono");
      cell(tr, c.minAgents, "num");
      var acts = el("td", "acts");
      var edit = el("button", null, "Change");
      edit.addEventListener("click", function () {
        $("cl-id").value = c.id;
        $("cl-name").value = c.name;
        $("cl-zone").value = c.zone;
        $("cl-from").value = c.cover.start;
        $("cl-to").value = c.cover.end;
        $("cl-heads").value = c.minAgents;
      });
      acts.appendChild(edit);
      var remove = el("button", "danger", "Remove");
      remove.addEventListener("click", function () {
        api("DELETE", "/api/client?id=" + encodeURIComponent(c.id))
          .then(function () { flash("Removed " + c.id + ".", "ok"); return reload(); })
          .catch(function (err) { flash(err.message, "bad"); });
      });
      acts.appendChild(remove);
      tr.appendChild(acts);
      clients.appendChild(tr);
    });
    $("client-empty").hidden = state.clients.length > 0;
  }

  // The hourly equivalent of a rate, for display only. The server never
  // divides before it multiplies, so this figure is a convenience and not the
  // number any pay line is built from.
  function hourlyOf(rate) {
    if (rate.basis === "hourly") return rate.amount;
    var day = state.policy.normalDayMinutes || 480;
    return Math.round(rate.amount * 60 / day);
  }

  function saveAgent() {
    var payload = {
      id: $("a-id").value,
      name: $("a-name").value,
      team: $("a-team").value,
      active: true,
      note: "",
      restDay: $("a-restday").value === "" ? null : parseInt($("a-restday").value, 10),
      rate: { basis: $("a-basis").value, amount: centavosOf($("a-rate").value) }
    };
    api("PUT", "/api/agent", payload).then(function (saved) {
      flash("Saved " + saved.name + ".", "ok");
      ["a-id", "a-name", "a-team", "a-rate"].forEach(function (id) { $(id).value = ""; });
      return reload();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function saveClient() {
    var payload = {
      id: $("cl-id").value,
      name: $("cl-name").value,
      zone: $("cl-zone").value,
      cover: { start: $("cl-from").value, end: $("cl-to").value },
      minAgents: parseInt($("cl-heads").value, 10) || 0,
      note: ""
    };
    api("PUT", "/api/client", payload).then(function (saved) {
      flash("Saved " + saved.name + ".", "ok");
      ["cl-id", "cl-name"].forEach(function (id) { $(id).value = ""; });
      return reload();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  // Pesos typed in a box, as whole centavos. Parsed here only to send; the
  // server parses it again and is the one that decides.
  function centavosOf(text) {
    var cleaned = String(text).replace(/[,\s₱P]/g, "");
    if (!cleaned) return 0;
    var parts = cleaned.split(".");
    var whole = parseInt(parts[0] || "0", 10) || 0;
    var fraction = parts.length > 1 ? parseInt((parts[1] + "00").slice(0, 2), 10) || 0 : 0;
    return whole * 100 + fraction;
  }

  /* ---------- settings ---------- */

  function renderSettings() {
    var p = state.policy, f = state.floors;
    $("p-shop").value = state.shop.name || "";
    $("p-zone").value = p.homeZone;
    $("p-night").value = p.nightDiffBp / 100;
    $("p-ot").value = p.overtimeBp / 100;
    $("p-restot").value = p.restDayOvertimeBp / 100;
    $("p-rest").value = p.restDayPremiumBp / 100;
    $("p-special").value = p.specialDayBp / 100;
    $("p-holiday").value = p.regularHolidayBp / 100;
    $("p-special-rest").value = p.specialRestDayBp ? p.specialRestDayBp / 100 : "";
    $("p-holiday-rest").value = p.holidayRestDayBp ? p.holidayRestDayBp / 100 : "";
    $("p-night-from").value = p.nightWindow.start;
    $("p-night-to").value = p.nightWindow.end;
    $("p-day").value = p.normalDayMinutes;
    $("p-late").value = p.lateGraceMinutes;
    $("p-early").value = p.earlyLogoutGraceMinutes;
    $("p-target").value = p.adherenceTargetBp / 100;
    $("p-interval").value = String(p.intervalMinutes);
    $("p-backdate").value = p.backdateGraceMinutes;
    $("p-ot-grace").value = p.overtimeGraceMinutes;

    $("floor-night").textContent = "art. 86 · min " + pct(f.nightDiffBp);
    $("floor-ot").textContent = "art. 87 · min " + pct(f.overtimeBp);
    $("floor-restot").textContent = "art. 87 · min " + pct(f.restDayOvertimeBp);
    $("floor-rest").textContent = "art. 93 · min " + pct(f.restDayPremiumBp);
    $("floor-special").textContent = "art. 93 · min " + pct(f.restDayPremiumBp);
    $("floor-holiday").textContent = "art. 94 · min " + pct(f.regularHolidayBp);
    $("floor-special-rest").textContent = "art. 93(c) · min " + pct(f.specialRestDayBp);
    $("floor-holiday-rest").textContent = "DOLE holiday pay rules · min " + pct(f.holidayRestDayBp);
    $("floor-day").textContent = "art. 83 · max " + hours(f.normalDayMinutes);
  }

  /* A file saved before 22 December 2026 has no rate for a holiday or special
     day on the rest day. Nothing changes until the shop presses the button. */
  function renderOutdated() {
    var box = $("outdated");
    clear(box);
    if (!state.restDayRatesMissing) return;
    var f = state.floors;
    var card = el("div", "flash");
    card.appendChild(el("p", null,
      "Your saved settings have no rate for a holiday or special day that is also the agent's rest day, so those shifts are priced too low. " +
      "The minimum is " + pct(10000 + f.specialRestDayBp) + " of the rate for a special day on the rest day (this tool used the higher of the two single-day premiums) and " +
      pct((10000 + f.regularHolidayBp) * (10000 + f.holidayRestDayBp) / 10000) + " for a regular holiday on the rest day (this tool used the holiday rate alone). " +
      "This was always the rule; this tool left it out until 22 December 2026, so check what you have already paid. " +
      "Shifts on the roster marked as both: " + state.holidayRestDays + "."));
    var buttons = el("div", "btnrow");
    var button = el("button", "btn ghost", "Use these rates");
    button.type = "button";
    button.addEventListener("click", function () {
      api("POST", "/api/settings/rest-day-rates").then(function () {
        flash("Saved. Shifts on a holiday or special day that is also the rest day now use the higher rate, earlier ones included.", "ok");
        return reload();
      }).catch(function (err) { flash(err.message, "bad"); });
    });
    buttons.appendChild(button);
    card.appendChild(buttons);
    box.appendChild(card);
  }

  function saveSettings() {
    var payload = {
      shop: { name: $("p-shop").value, note: state.shop.note || "" },
      policy: {
        homeZone: $("p-zone").value,
        lateGraceMinutes: parseInt($("p-late").value, 10) || 0,
        earlyLogoutGraceMinutes: parseInt($("p-early").value, 10) || 0,
        earlyLoginMinutes: state.policy.earlyLoginMinutes,
        overtimeGraceMinutes: parseInt($("p-ot-grace").value, 10) || 0,
        adherenceTargetBp: Math.round(parseFloat($("p-target").value) * 100) || 0,
        intervalMinutes: parseInt($("p-interval").value, 10) || 30,
        backdateGraceMinutes: parseInt($("p-backdate").value, 10) || 0,
        futureGraceMinutes: state.policy.futureGraceMinutes,
        normalDayMinutes: parseInt($("p-day").value, 10) || 480,
        nightWindow: { start: $("p-night-from").value, end: $("p-night-to").value },
        nightDiffBp: Math.round(parseFloat($("p-night").value) * 100) || 0,
        overtimeBp: Math.round(parseFloat($("p-ot").value) * 100) || 0,
        restDayOvertimeBp: Math.round(parseFloat($("p-restot").value) * 100) || 0,
        restDayPremiumBp: Math.round(parseFloat($("p-rest").value) * 100) || 0,
        specialDayBp: Math.round(parseFloat($("p-special").value) * 100) || 0,
        regularHolidayBp: Math.round(parseFloat($("p-holiday").value) * 100) || 0,
        specialRestDayBp: Math.round(parseFloat($("p-special-rest").value) * 100) || 0,
        holidayRestDayBp: Math.round(parseFloat($("p-holiday-rest").value) * 100) || 0
      }
    };
    api("PUT", "/api/settings", payload).then(function () {
      flash("Settings saved.", "ok");
      return reload();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  /* ---------- import and export ---------- */

  function importFile(input, path, describe) {
    var file = input.files && input.files[0];
    if (!file) { flash("Choose a CSV file first.", "bad"); return; }
    file.text().then(function (text) {
      return api("POST", path, text);
    }).then(function (report) {
      var holder = $("import-report");
      clear(holder);
      var box = el("div", "verdict " + (report.accepted ? "yes" : "unknown"));
      box.appendChild(el("div", "k", describe));
      box.appendChild(el("div", "v", report.accepted + " of " + report.read + " rows accepted"));
      if (report.warnings && report.warnings.length) {
        var list = el("ul", "warn-list");
        report.warnings.forEach(function (w) { list.appendChild(el("li", null, w)); });
        box.appendChild(list);
      }
      holder.appendChild(box);
      input.value = "";
      return reload();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function refreshLinks() {
    var q = query();
    [["dl-adherence", "/api/adherence.csv"], ["dl-adherence2", "/api/adherence.csv"],
     ["dl-intervals", "/api/intervals.csv"], ["dl-payroll", "/api/payroll.csv"],
     ["dl-payroll2", "/api/payroll.csv"], ["dl-roster", "/api/roster.csv"]
    ].forEach(function (pair) {
      var node = $(pair[0]);
      if (node) node.href = pair[1] + q;
    });
    ["dl-attendance", "dl-attendance2"].forEach(function (id) {
      var node = $(id);
      if (node) node.href = "/api/attendance.csv";
    });
  }

  /* ---------- tabs and wiring ---------- */

  var renderers = {
    today: renderToday,
    roster: renderRoster,
    adherence: renderAdherence,
    coverage: renderCoverage,
    payroll: renderPay,
    log: renderLog,
    people: function () { renderPeople(); return Promise.resolve(); },
    data: function () { renderSettings(); return Promise.resolve(); }
  };
  var openTab = "today";

  function showTab(name) {
    openTab = name;
    Object.keys(renderers).forEach(function (key) {
      var panel = $("panel-" + key);
      if (panel) panel.hidden = key !== name;
    });
    document.querySelectorAll("[data-tab]").forEach(function (button) {
      button.setAttribute("aria-pressed", button.getAttribute("data-tab") === name ? "true" : "false");
    });
    renderCurrent();
  }

  function renderCurrent() {
    refreshLinks();
    var render = renderers[openTab];
    if (!render) return Promise.resolve();
    return render().catch(function (err) { flash(err.message, "bad"); });
  }

  function reload() {
    return api("GET", "/api/state").then(function (data) {
      state = data;
      $("data-file").textContent = data.dataFile.split("/").pop();
      $("data-file-full").textContent = "This register: " + data.dataFile;
      refreshSelects();
      renderPeople();
      renderSettings();
      renderOutdated();
      return renderCurrent();
    });
  }

  function boot() {
    document.querySelectorAll("[data-tab]").forEach(function (button) {
      button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
    });
    ["f-from", "f-to", "f-agent", "f-client"].forEach(function (id) {
      $(id).addEventListener("change", renderCurrent);
    });
    $("s-date").addEventListener("change", dayChanged);
    $("s-agent").addEventListener("change", dayChanged);
    $("s-save").addEventListener("click", saveShift);
    $("s-clear").addEventListener("click", clearShiftForm);
    $("s-client").addEventListener("change", function () {
      var client = state.clients.filter(function (c) { return c.id === $("s-client").value; })[0];
      if (client) $("s-zone").value = client.zone;
    });
    $("c-save").addEventListener("click", recordFromForm);
    $("c-cancel").addEventListener("click", cancelCorrection);
    $("a-save").addEventListener("click", saveAgent);
    $("cl-save").addEventListener("click", saveClient);
    $("p-save").addEventListener("click", saveSettings);
    $("import-roster-go").addEventListener("click", function () {
      var mode = document.querySelector("input[name=roster-mode]:checked").value;
      importFile($("import-roster"), "/api/roster.csv?mode=" + mode, "Roster import, " + mode);
    });
    $("import-attendance-go").addEventListener("click", function () {
      var reason = encodeURIComponent($("import-reason").value);
      importFile($("import-attendance"), "/api/attendance.csv?reason=" + reason, "Attendance import, append only");
    });

    reload().then(function () {
      // A fresh register opens on the week around today, which is the window
      // an ops lead actually wants to see.
      if (!$("f-from").value && state.today) {
        var today = new Date(state.today + "T00:00:00Z");
        var from = new Date(today.getTime() - 6 * 86400000);
        $("f-from").value = from.toISOString().slice(0, 10);
        $("f-to").value = state.today;
        $("s-date").value = state.today;
        return renderCurrent();
      }
    }).catch(function (err) {
      flash("Could not read the register: " + err.message, "bad");
    });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();
