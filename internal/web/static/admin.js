"use strict";

// The Admin tab. This file and its markup are served to admins only (GET /admin.js is an
// admin route, access.go), and every call below goes to /api/admin/*, which the server refuses
// to anyone else whatever this page does. It uses app.js's helpers: el, esc, getJSON, sendJSON,
// toast, confirmAction.
//
// Rules kept here: a password or a camera login is typed into a password field, sent once in a
// POST body and cleared from the form; nothing secret is ever read back. Every destructive action
// asks first. What stays on the command line says so where it would be.

(function () {
  const TEMPLATE = `
  <div class="panel apanel" id="aHealthPanel">
    <header><h2>Health</h2><span class="hbadge off" id="aHBadge">checking…</span></header>
    <div class="form">
      <div class="actions">
        <button class="btn" id="aHRefresh" type="button">Refresh</button>
        <label class="acheck"><input type="checkbox" id="aHAuto"> auto refresh every 30 s</label>
      </div>
      <p class="hint" id="aHNote" role="status"></p>
      <div class="hint hbad hide" id="aHError"></div>
      <div id="aHGroups"></div>
      <p class="hint">The same checks as <code>holocron doctor</code>, run inside the web app; a line in warn or fail comes with the command that fixes it. The environment line describes the web app's own environment, not your window's.</p>
    </div>
  </div>

  <div class="panel apanel" id="aOnlinePanel">
    <header><h2>Who is online</h2><span class="muted" id="aOnCount"></span></header>
    <div class="ascroll"><table class="ausers">
      <thead><tr><th>User</th><th>Role</th><th>Now</th><th>Where</th><th>Signed in from</th><th>Signed in</th><th>Last activity</th><th></th></tr></thead>
      <tbody id="aOnSigned"></tbody>
    </table></div>
    <h3 class="ahead">Watching</h3>
    <div class="ascroll"><table class="ausers">
      <thead><tr><th>User</th><th>Camera</th><th>Stream</th><th>Sessions</th><th>Since</th><th>Where</th></tr></thead>
      <tbody id="aOnWatch"></tbody>
    </table></div>
    <p class="formnote" id="aEndNote"></p>
    <p class="hint" id="aOnNote">Online means a page of that login polled in the last minute. Addresses are kept in memory only. Same list as <code>holocron user sessions</code>, which also prints the bandwidth figures shown in the Dashboard's Who's online section; refreshed every 15 s while this page is visible.</p>
  </div>

  <div class="panel apanel" id="aUsersPanel">
    <header><h2>Users</h2><span class="muted" id="aUsersCount"></span></header>
    <div class="ascroll"><table class="ausers">
      <thead><tr><th>Name</th><th>Role</th><th>Created</th><th>Last sign-in</th><th>Locked out</th><th></th></tr></thead>
      <tbody id="aUsers"></tbody>
    </table></div>
    <form class="form aform" id="aAddUser" autocomplete="off">
      <h3>Add a user</h3>
      <div class="field"><label for="aNewName">Name</label><input id="aNewName" autocomplete="off" spellcheck="false" required></div>
      <div class="field"><label for="aNewPass">Password</label><input id="aNewPass" type="password" autocomplete="new-password" required>
        <span class="hint">12 to 128 characters, not the name.</span></div>
      <div class="field"><label for="aNewRole">Role</label><select id="aNewRole"><option value="viewer">viewer: watches live and footage</option><option value="admin">admin: manages everything</option></select></div>
      <div class="actions"><button class="btn primary" type="submit">Add user</button><span class="formnote" id="aAddNote"></span></div>
    </form>
    <form class="form aform" id="aSetPass" autocomplete="off">
      <h3>Set a password</h3>
      <div class="field"><label for="aPassUser">User</label><select id="aPassUser"></select></div>
      <div class="field"><label for="aPassNew">New password</label><input id="aPassNew" type="password" autocomplete="new-password" required>
        <span class="hint">Ends that user's other sessions; yours stays signed in.</span></div>
      <div class="actions"><button class="btn" type="submit">Set password</button><span class="formnote" id="aPassNote"></span></div>
    </form>
    <p class="hint apad">There is always at least one admin: the last one can be neither removed nor made a viewer. A role change ends that user's other sessions and applies at once.</p>
  </div>

  <div class="panel apanel">
    <header><h2>Shared camera login</h2><span class="muted" id="aCamStore"></span></header>
    <div class="form">
      <p class="hint">Every camera that has no login of its own (Settings, Cameras) uses this one.</p>
      <p id="aCamState" class="hint"></p>
      <form id="aCamForm" class="aform" autocomplete="off">
        <div class="field"><label for="aCamUser">Camera user name</label><input id="aCamUser" autocomplete="off" spellcheck="false">
          <span class="hint">Leave empty to keep the stored one.</span></div>
        <div class="field"><label for="aCamPass">Camera password</label><input id="aCamPass" type="password" autocomplete="new-password">
          <span class="hint">Leave empty to keep the stored one. It is never shown again, here or anywhere.</span></div>
        <div class="actions"><button class="btn primary" type="submit">Store the camera login</button><span class="formnote" id="aCamNote" role="status"></span></div>
      </form>
      <p class="hint">Importing the old <code>camera_creds.xml</code> stays on the command line (<code>holocron secret import</code>): this page never names files on the PC.</p>
    </div>
  </div>

  <div class="panel apanel">
    <header><h2>Settings keys</h2><span class="muted" id="aKeysPath"></span></header>
    <p class="hint apad">The keys <code>holocron config set</code> may change. A value is read as the command line reads it: JSON when it is valid JSON (<code>true</code>, <code>30</code>, <code>null</code>, <code>["a"]</code>), text otherwise. Every change is checked first; nothing is written when it would not be valid.</p>
    <div class="ascroll"><table class="akeys">
      <thead><tr><th>Key</th><th>Value</th><th>Default</th><th>Rule</th><th></th></tr></thead>
      <tbody id="aKeys"></tbody>
    </table></div>
  </div>

  <div class="panel apanel">
    <header><h2>Certificate authority (HTTPS on the LAN)</h2></header>
    <div class="form">
      <p id="aTlsState" class="hint"></p>
      <p><code id="aTlsFp" class="abreak"></code></p>
      <div class="actions"><a class="btn" id="aTlsDownload" href="api/admin/tls/ca.crt" download="ipcctv-local-ca.crt">Download the CA certificate</a></div>
      <p class="hint">The file is the CA certificate only; its key never leaves the PC. Install it once on each device and check the fingerprint above first.
        iPhone (not tested with Holocron): open the file, install it under Settings &gt; General &gt; VPN &amp; Device Management, then turn it on under Settings &gt; General &gt; About &gt; Certificate Trust Settings.
        Android: Settings &gt; Security &gt; Install a certificate &gt; CA certificate. Windows: double-click &gt; Install &gt; Trusted Root Certification Authorities.</p>
      <form id="aRotate" class="aform" autocomplete="off">
        <div class="field"><label for="aRotateWord">Rotate: type ROTATE to confirm</label><input id="aRotateWord" autocomplete="off" spellcheck="false">
          <span class="hint">Deletes the CA and the server certificate; a new pair is made at the next start of the web app, and EVERY device must install the new CA.</span></div>
        <div class="actions"><button class="btn danger" type="submit">Rotate the CA</button><span class="formnote" id="aRotateNote"></span></div>
      </form>
    </div>
  </div>

  <div class="panel apanel">
    <header><h2>Maintenance</h2></header>
    <div class="form">
      <div class="actions"><button class="btn" id="aPrune" type="button">Preview the pruner</button><span class="formnote" id="aPruneNote"></span></div>
      <div id="aPruneOut"></div>
      <p class="hint">A preview deletes nothing. Running the pruner by hand stays on the command line (<code>holocron prune --now --yes</code>, only while no recorder runs); the running recorder prunes on its own.</p>
      <h3>Archive</h3>
      <div class="ascroll"><table>
        <thead><tr><th>Folder</th><th>Camera</th><th class="num">Segments</th><th class="num">GB</th><th>Oldest</th><th>Newest</th></tr></thead>
        <tbody id="aArchive"></tbody>
      </table></div>
      <p class="hint" id="aArchiveSum"></p>
      <h3>Log levels</h3>
      <p class="hint" id="aLevels"></p>
      <form id="aLevelForm" class="aform" autocomplete="off">
        <div class="field"><label for="aLevelComp">Component</label><input id="aLevelComp" list="aComps" value="all" spellcheck="false">
          <datalist id="aComps"><option value="all"><option value="supervisor"><option value="ffmpeg"><option value="relay"><option value="live"><option value="prune"><option value="alerts"><option value="ctlapi"><option value="host"><option value="web"><option value="auth"><option value="cli"></datalist></div>
        <div class="field"><label for="aLevelValue">Level</label><select id="aLevelValue"><option>error</option><option>warn</option><option selected>info</option><option>debug</option><option>trace</option></select></div>
        <label class="acheck"><input type="checkbox" id="aLevelSave"> also save it in the configuration</label>
        <div class="actions"><button class="btn" type="submit">Change the level</button><span class="formnote" id="aLevelNote"></span></div>
      </form>
    </div>
  </div>

  <div class="panel apanel">
    <header><h2>Autostart</h2></header>
    <div class="form">
      <p id="aAuto" class="hint"></p>
      <ul class="events" id="aAutoOld"></ul>
      <label class="acheck hide" id="aAutoOkWrap"><input type="checkbox" id="aAutoOk"> I know a PowerShell system task is enabled; switch holocron's autostart on anyway</label>
      <div class="actions">
        <button class="btn" id="aAutoOn" type="button">Enable</button>
        <button class="btn danger" id="aAutoOff" type="button">Disable</button>
        <span class="formnote" id="aAutoNote"></span>
      </div>
      <p class="hint">Creating or removing the autostart entry stays on the command line (<code>holocron install</code>, <code>holocron uninstall</code>): they create operating-system entries, which a browser should not.</p>
    </div>
  </div>

  <div class="panel apanel" id="aSystemPanel">
    <header><h2>System</h2></header>
    <div class="form">
      <h3>About this Holocron</h3>
      <dl class="about">
        <dt>Version</dt><dd id="aAboutVersion">-</dd>
        <dt>Platform</dt><dd id="aAboutPlatform">-</dd>
        <dt>Go</dt><dd id="aAboutGo">-</dd>
        <dt>Recording since</dt><dd id="aAboutStarted">-</dd>
      </dl>
      <h3>Reload configuration</h3>
      <p class="hint">Re-reads <code>cameras.json</code> and <code>holocron.config.json</code> now instead of at the next check. Live view on or off applies at once; other changed settings still need a restart. Recording carries on.</p>
      <div class="actions"><button class="btn" id="aReload" type="button">Reload configuration</button><span class="formnote" id="aReloadNote" role="status"></span></div>
      <div class="dzone" role="group" aria-labelledby="aDangerTitle">
        <h3 id="aDangerTitle">Danger zone</h3>
        <div class="dzrow">
          <div><b>Stop Holocron</b>
            <p class="hint">Stops recording on every camera, live view and the relay. When Holocron was started with <code>holocron up</code> (the usual way), this page stops too.</p></div>
          <button class="btn danger" id="aStop" type="button" aria-haspopup="dialog">Stop Holocron…</button>
        </div>
      </div>
    </div>
  </div>

  <dialog id="aStopDialog" class="dangerdialog" aria-labelledby="aStopTitle" aria-describedby="aStopBody">
    <form method="dialog" id="aStopForm">
      <h2 id="aStopTitle">Stop Holocron?</h2>
      <div id="aStopBody">
        <p>This stops everything Holocron runs on this PC:</p>
        <ul class="dlist">
          <li>recording on every camera (the ffmpeg recorders)</li>
          <li>live view and the camera relay</li>
          <li>when it was started with <code>holocron up</code> (the usual way): the Holocron host and this web page, which stops answering</li>
        </ul>
        <p><b>No footage is recorded until Holocron is started again.</b> To start it again: run <code>holocron up --detach</code> on the PC, sign in again (the logon task, systemd unit or launchd agent starts it when autostart is on), or start it from your service manager.</p>
      </div>
      <div class="field"><label for="aStopWord">Type STOP to confirm</label><input id="aStopWord" autocomplete="off" spellcheck="false" autocapitalize="characters"></div>
      <div class="actions">
        <button class="btn" value="cancel" id="aStopCancel" autofocus>Cancel</button>
        <button class="btn danger" value="stop" id="aStopGo" disabled>Stop Holocron</button>
      </div>
    </form>
  </dialog>`;

  let built = false;
  let users = { users: [], self: "" };

  const text = (v) => (v === undefined ? "" : typeof v === "string" ? v : JSON.stringify(v));
  const day = (iso) => (iso ? String(iso).slice(0, 10) : "-");

  function say(id, cls, message) {
    const target = el(id);
    target.className = "formnote" + (cls ? " " + cls : "");
    target.textContent = message || "";
  }

  // post sends one change and reports it in the note; it returns the payload when it worked.
  async function post(path, body, noteId) {
    say(noteId, "", "Working…");
    try {
      const { ok, payload } = await sendJSON("POST", path, body);
      if (!ok) {
        say(noteId, "bad", payload.error || "refused");
        return null;
      }
      say(noteId, "good", payload.message || "Done.");
      return payload;
    } catch (err) {
      say(noteId, "bad", "The server could not be reached: " + (err.message || err));
      return null;
    }
  }

  // ---------------------------------------------------------------- health
  // The same document `holocron doctor --json` prints (GET /api/admin/health). Every text from it
  // (file names, log lines, fix commands) goes in with textContent, never as markup.
  const VERDICT = { HEALTHY: "good", DEGRADED: "warn", BROKEN: "crit", "NOT RUNNING": "off" };
  const HEALTH_EVERY_MS = 30000;
  const HEALTH_GIVE_UP_MS = 20000; // the server answers within 13 s
  let healthBusy = false;
  let healthAt = 0;
  let healthTimer = null;
  const healthOpen = new Map(); // group -> what the user chose; absent: open only when it has a warn or fail

  function node(tag, cls, content) {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    if (content !== undefined) n.textContent = content;
    return n;
  }

  function setBadge(verdict) {
    const badge = el("aHBadge");
    badge.className = "hbadge " + (VERDICT[verdict] || "off");
    badge.textContent = verdict || "unknown";
  }

  async function copyText(button, value) {
    let done = false;
    try {
      if (navigator.clipboard && window.isSecureContext) { await navigator.clipboard.writeText(value); done = true; }
    } catch (err) { /* fall back below */ }
    if (!done) {
      // a plain-http page (the PC's loopback address is secure, a LAN one is not) has no clipboard API
      const area = document.createElement("textarea");
      area.value = value;
      area.setAttribute("readonly", "");
      area.className = "hcopyarea";
      document.body.appendChild(area);
      area.select();
      try { done = document.execCommand("copy"); } catch (err) { done = false; }
      area.remove();
    }
    button.textContent = done ? "Copied" : "Select it by hand";
    setTimeout(() => { button.textContent = "Copy"; }, 1800);
  }

  function checkRow(c) {
    const row = node("div", "hcheck");
    row.appendChild(node("span", "hlevel " + (["ok", "info", "warn", "fail"].includes(c.level) ? c.level : "info"), c.level));
    row.appendChild(node("span", "htitle", c.title));
    row.appendChild(node("span", "hdetail", c.detail));
    if (c.fix && (c.level === "warn" || c.level === "fail")) {
      const fix = node("div", "hfix");
      fix.appendChild(node("pre", "hfixtext", c.fix));
      const copy = node("button", "btn small", "Copy");
      copy.type = "button";
      copy.onclick = () => copyText(copy, c.fix);
      fix.appendChild(copy);
      row.appendChild(fix);
    }
    return row;
  }

  function renderHealth(rep, checkedAt) {
    el("aHError").classList.add("hide");
    const sum = rep.summary || {};
    setBadge(sum.verdict);
    const counts = [sum.failures + " failure(s)", sum.warnings + " warning(s)", sum.ok + " ok", sum.info + " info"];
    const when = checkedAt ? new Date(checkedAt) : null;
    el("aHNote").textContent = (when && !isNaN(when) ? "Checked " + when.toLocaleTimeString() + ", took " + ((sum.elapsedMs || 0) / 1000).toFixed(1) + " s. " : "") + counts.join(", ") + ".";
    const box = el("aHGroups");
    box.textContent = "";
    for (const group of rep.groups || []) {
      const checks = (rep.checks || []).filter((c) => c.group === group);
      const bad = checks.filter((c) => c.level === "warn" || c.level === "fail");
      const det = node("details", "hgroup");
      det.open = healthOpen.has(group) ? healthOpen.get(group) : bad.length > 0;
      const head = node("summary", "hhead");
      head.appendChild(node("span", "hname", group));
      head.appendChild(node("span", "hcount " + (checks.some((c) => c.level === "fail") ? "fail" : bad.length ? "warn" : "ok"),
        bad.length ? bad.length + " to look at" : checks.length + " ok"));
      head.onclick = () => healthOpen.set(group, !det.open); // the click comes before the toggle
      det.appendChild(head);
      for (const c of checks) det.appendChild(checkRow(c));
      box.appendChild(det);
    }
  }

  function healthFailed(message) {
    setBadge("");
    el("aHNote").textContent = "";
    el("aHGroups").textContent = "";
    const box = el("aHError");
    box.textContent = message;
    box.classList.remove("hide");
  }

  async function loadHealth() {
    if (healthBusy) return;
    healthBusy = true;
    const button = el("aHRefresh");
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
    el("aHNote").textContent = "checking… up to 13 s";
    const abort = new AbortController();
    const giveUp = setTimeout(() => abort.abort(), HEALTH_GIVE_UP_MS);
    try {
      const response = await fetch("api/admin/health", { cache: "no-store", signal: abort.signal });
      const raw = await response.text();
      if (!response.ok) {
        healthFailed("The health check failed: HTTP " + response.status + " " + raw.trim().slice(0, 400));
        return;
      }
      const payload = JSON.parse(raw);
      renderHealth(payload.health || {}, payload.checkedAt);
      healthAt = Date.now();
    } catch (err) {
      healthFailed("The health check could not be completed: " + (abort.signal.aborted ? "no answer within " + HEALTH_GIVE_UP_MS / 1000 + " s" : (err.message || err)));
    } finally {
      clearTimeout(giveUp);
      healthBusy = false;
      button.disabled = false;
      button.removeAttribute("aria-busy");
    }
  }

  // The timer only asks while the page is visible and the Admin tab is the one shown.
  function healthTick() {
    const section = document.querySelector('section[data-tab="admin"]');
    if (document.hidden || section.classList.contains("hide")) return;
    loadHealth();
  }

  function setHealthAuto() {
    clearInterval(healthTimer);
    healthTimer = el("aHAuto").checked ? setInterval(healthTick, HEALTH_EVERY_MS) : null;
  }

  // ---------------------------------------------------------------- users
  async function loadUsers() {
    try {
      users = await getJSON("api/admin/users");
    } catch (err) {
      el("aUsers").innerHTML = '<tr><td colspan="6">' + esc(err.message || err) + "</td></tr>";
      return;
    }
    el("aUsersCount").textContent = users.users.length + " user" + (users.users.length === 1 ? "" : "s");
    el("aUsers").innerHTML = users.users.map((u) => {
      const other = u.role === "admin" ? "viewer" : "admin";
      const me = u.username === users.self ? ' <span class="muted">(you)</span>' : "";
      const lock = users.lockoutsKnown ? (u.locked ? "locked" : "-") : "unknown here";
      return "<tr><td>" + esc(u.username) + me + '</td><td data-label="Role">' + esc(u.role) + '</td><td data-label="Created">' + esc(day(u.createdAt)) + '</td><td data-label="Last sign-in">' + esc(u.lastSignIn ? new Date(u.lastSignIn).toLocaleString() : "never") + '</td><td data-label="Locked out">' + esc(lock) + "</td>" +
        '<td class="abtns"><button class="btn small" data-u="' + esc(u.username) + '" data-act="role" data-to="' + other + '">Make ' + other + "</button>" +
        '<button class="btn small" data-u="' + esc(u.username) + '" data-act="unlock">Unlock</button>' +
        '<button class="btn small danger" data-u="' + esc(u.username) + '" data-act="remove">Remove</button></td></tr>';
    }).join("");
    el("aPassUser").innerHTML = users.users.map((u) => '<option value="' + esc(u.username) + '">' + esc(u.username) + "</option>").join("");
  }

  async function userAction(button) {
    const name = button.dataset.u;
    const act = button.dataset.act;
    if (act === "remove") {
      const go = await confirmAction({ title: "Remove " + name + "?", body: "The account and every session of it end now. Its recordings are not affected.", go: "Remove" });
      if (!go) return;
      if (await post("api/admin/users/remove", { username: name }, "aAddNote")) loadUsers();
    } else if (act === "role") {
      const to = button.dataset.to;
      if (to === "viewer") {
        const self = name === users.self;
        const go = await confirmAction({ title: "Make " + name + " a viewer?", body: self ? "You lose the Admin tab at once." : name + " can then only watch; other sessions of " + name + " end.", go: "Make viewer" });
        if (!go) return;
      }
      if (await post("api/admin/users/role", { username: name, role: to }, "aAddNote")) {
        if (name === users.self && to === "viewer") location.reload();
        else loadUsers();
      }
    } else if (act === "unlock") {
      if (await post("api/admin/users/unlock", { username: name }, "aAddNote")) loadUsers();
    }
  }

  // ---------------------------------------------------------------- camera login
  async function loadCamera() {
    try {
      const st = (await getJSON("api/admin/camera-login")).cameraLogin;
      const word = (b) => (b ? "present" : "not set");
      el("aCamStore").textContent = st.backend ? st.backend + " store" : "";
      let line = "User name: " + word(st.user) + ". Password: " + word(st.password) + ".";
      if (st.fromEnvironment) line += " HOLOCRON_CAMERA_USER and HOLOCRON_CAMERA_PASSWORD are set for this process and win over the store.";
      if (st.readOnly) line += " The env store is read only: nothing can be stored from here.";
      if (st.storeError) line += " The store cannot be opened: " + st.storeError;
      el("aCamState").textContent = line;
      el("aCamForm").dataset.present = st.user || st.password ? "1" : "";
    } catch (err) {
      el("aCamState").textContent = err.message || String(err);
    }
  }

  async function saveCamera(event) {
    event.preventDefault();
    const user = el("aCamUser").value;
    const password = el("aCamPass").value;
    if (!user && !password) { say("aCamNote", "bad", "Type the user name, the password, or both."); return; }
    if (el("aCamForm").dataset.present) {
      const go = await confirmAction({ title: "Replace the camera login?", body: "The stored value is overwritten; the old one cannot be shown or restored.", go: "Replace" });
      if (!go) return;
    }
    const done = await post("api/admin/camera-login", { user, password }, "aCamNote");
    el("aCamPass").value = "";
    if (done) { el("aCamUser").value = ""; loadCamera(); }
  }

  // ---------------------------------------------------------------- settings keys
  async function loadKeys() {
    let payload;
    try {
      payload = await getJSON("api/admin/config");
    } catch (err) {
      el("aKeys").innerHTML = '<tr><td colspan="5">' + esc(err.message || err) + "</td></tr>";
      return;
    }
    el("aKeysPath").textContent = payload.path || "";
    el("aKeys").innerHTML = payload.keys.map((k, i) => {
      const id = "aK" + i;
      const keyCell = k.pattern
        ? "<code>logging.levels.&lt;component&gt;</code>" + '<input id="' + id + 'c" class="akeyin" placeholder="component" aria-label="Component for logging.levels" spellcheck="false">'
        : "<code>" + esc(k.key) + "</code>";
      const notes = (k.restart ? '<span class="hint">applies at the next start</span>' : '<span class="hint">applied at once when running</span>') +
        (k.warning ? '<span class="hint awarn">' + esc(k.warning) + "</span>" : "");
      return '<tr data-key="' + esc(k.key) + '" data-i="' + i + '"' + (k.warning ? ' data-warn="' + esc(k.warning) + '"' : "") + ">" +
        "<td>" + keyCell + "</td>" +
        '<td><input id="' + id + '" class="akeyin" aria-label="Value of ' + esc(k.key) + '" spellcheck="false" value="' + esc(k.pattern ? "" : text(k.value)) + '">' +
        '<span class="formnote" id="' + id + 'n"></span></td>' +
        '<td data-label="Default"><code>' + esc(text(k.default)) + '</code></td><td data-label="Rule">' + esc(k.rule) + notes + "</td>" +
        '<td class="abtns"><button class="btn small" data-kact="set">Save</button>' +
        (k.set ? '<button class="btn small" data-kact="unset">Default</button>' : "") + "</td></tr>";
    }).join("");
  }

  async function keyAction(button) {
    const row = button.closest("tr");
    const i = row.dataset.i;
    let key = row.dataset.key;
    if (key.endsWith(".*")) {
      const comp = el("aK" + i + "c").value.trim();
      if (!comp) { say("aK" + i + "n", "bad", "Name the component."); return; }
      key = key.slice(0, -1) + comp;
    }
    if (row.dataset.warn) {
      const go = await confirmAction({ title: "Change " + key + "?", body: row.dataset.warn, go: "Change it" });
      if (!go) return;
    }
    const set = button.dataset.kact === "set";
    const body = set ? { key, value: el("aK" + i).value } : { key };
    say("aK" + i + "n", "", "Saving…");
    const { ok, payload } = await sendJSON("POST", set ? "api/admin/config/set" : "api/admin/config/unset", body);
    if (!ok) {
      const lines = (payload.invalid || []).map((p) => (p.field ? p.field + ": " : "") + p.message);
      say("aK" + i + "n", "bad", lines.length ? lines.join("; ") : payload.error || "refused");
      return;
    }
    await loadKeys();
    toast("good", payload.message || "Saved.");
  }

  // ---------------------------------------------------------------- TLS
  async function loadTls() {
    try {
      const t = await getJSON("api/admin/tls");
      el("aTlsDownload").classList.toggle("hide", !t.present);
      el("aTlsFp").parentElement.classList.toggle("hide", !t.present);
      if (!t.present) {
        el("aTlsState").textContent = "There is no local CA yet: it is made when the web app starts with web.tlsListen set (or by holocron tls ca).";
        el("aTlsFp").textContent = "";
        return;
      }
      el("aTlsState").textContent = t.name + ", valid until " + t.notAfter + ". SHA-256 fingerprint:" +
        (t.lanListener ? "" : " (no LAN listener is configured: web.tlsListen is empty)");
      el("aTlsFp").textContent = t.sha256;
    } catch (err) {
      el("aTlsState").textContent = err.message || String(err);
    }
  }

  async function rotate(event) {
    event.preventDefault();
    if (el("aRotateWord").value !== "ROTATE") { say("aRotateNote", "bad", "Type ROTATE (capitals) to confirm."); return; }
    const go = await confirmAction({ title: "Rotate the certificate authority?", body: "Every phone and PC that trusts it must install the new CA after the next start of the web app.", go: "Rotate" });
    if (!go) return;
    await post("api/admin/tls/rotate", { confirm: el("aRotateWord").value }, "aRotateNote");
    el("aRotateWord").value = "";
    loadTls();
  }

  // ---------------------------------------------------------------- maintenance
  async function prunePreview() {
    say("aPruneNote", "", "Reading the archive…");
    try {
      const p = (await getJSON("api/admin/prune")).prune;
      say("aPruneNote", "", "");
      const gbOf = (b) => (b / 1073741824).toFixed(2);
      let html = "";
      if (p.refused) html += '<p class="formnote bad">Refused at the ' + esc(p.gate) + " gate: " + esc(p.refused) + "</p>";
      html += "<p>Free " + esc(p.freeGB.toFixed(2)) + " GB, reserve " + esc(p.reserveGB.toFixed(2)) + " GB, target " + esc(p.targetGB.toFixed(2)) +
        " GB. Would delete " + p.deletions.length + " file(s), " + gbOf(p.freedBytes) + " GB; free after " + esc(p.freeGBAfter.toFixed(2)) + " GB.</p>";
      if (p.blocked) html += '<p class="formnote bad">Blocked: below the reserve with nothing deletable left.</p>';
      if (p.breakerHeld) html += '<p class="formnote bad">Age rule held by the circuit breaker: ' + esc(p.breakerHeld) + "</p>";
      if (p.deletions.length) {
        html += '<ul class="events">' + p.deletions.slice(0, 20).map((d) => "<li><span class=\"t\">" + esc(d.path) + " (" + gbOf(d.bytes) + " GB, " + esc(d.reason) + ")</span></li>").join("") +
          (p.deletions.length > 20 ? "<li><span class=\"t\">… and " + (p.deletions.length - 20) + " more</span></li>" : "") + "</ul>";
      }
      if (p.note) html += '<p class="hint">' + esc(p.note) + "</p>";
      html += '<p class="hint">' + esc(p.stopLine || "") + "</p>";
      el("aPruneOut").innerHTML = html;
    } catch (err) {
      say("aPruneNote", "bad", err.message || String(err));
    }
  }

  async function loadArchive() {
    try {
      const a = (await getJSON("api/admin/archive")).archive;
      el("aArchive").innerHTML = a.cameras.map((c) => "<tr><td>" + esc(c.folder) + "</td><td>" + esc(c.camera || "-") + '</td><td class="num">' + c.segments +
        '</td><td class="num">' + (c.bytes / 1073741824).toFixed(2) + "</td><td>" + esc(c.oldest ? c.oldest.replace("T", " ").slice(0, 19) : "-") + "</td><td>" +
        esc(c.newest ? c.newest.replace("T", " ").slice(0, 19) : "-") + "</td></tr>").join("") || '<tr><td colspan="6">No camera folders yet.</td></tr>';
      let sum = "Total " + a.segments + " segment(s), " + (a.bytes / 1073741824).toFixed(2) + " GB; free " + a.freeGB.toFixed(2) + " GB, reserve " + a.reserveGB.toFixed(2) + " GB.";
      if (a.measuredGBPerDay !== null && a.measuredGBPerDay !== undefined) sum += " Measured " + a.measuredGBPerDay.toFixed(2) + " GB a day";
      if (a.projectedDaysRemaining !== null && a.projectedDaysRemaining !== undefined) sum += ", about " + a.projectedDaysRemaining.toFixed(1) + " days until the reserve";
      if (a.note) sum += " " + a.note;
      el("aArchiveSum").textContent = sum;
    } catch (err) {
      el("aArchiveSum").textContent = err.message || String(err);
    }
  }

  async function loadLevels() {
    try {
      const l = (await getJSON("api/admin/log")).levels;
      const comps = (m) => Object.keys(m || {}).sort().map((k) => k + "=" + m[k]).join(", ");
      let line = "Configured: " + (l.configured || "info") + (comps(l.configuredComponents) ? " (" + comps(l.configuredComponents) + ")" : "") + ". ";
      line += l.running ? "Running supervisor: " + l.default + (comps(l.components) ? " (" + comps(l.components) + ")" : "") + "." : "No supervisor answers: a change can only be saved in the configuration.";
      el("aLevels").textContent = line;
    } catch (err) {
      el("aLevels").textContent = err.message || String(err);
    }
  }

  async function setLevel(event) {
    event.preventDefault();
    const body = { component: el("aLevelComp").value.trim(), level: el("aLevelValue").value, save: el("aLevelSave").checked };
    if (await post("api/admin/log/level", body, "aLevelNote")) { loadLevels(); loadKeys(); }
  }

  // ---------------------------------------------------------------- autostart
  async function loadAutostart() {
    try {
      const rep = (await getJSON("api/admin/autostart")).autostart;
      const s = rep.autostart;
      let line;
      if (!s.installed) {
        line = "Not installed (" + s.mode + " " + s.name + "): holocron install creates it.";
      } else {
        line = s.mode + " " + s.name + ": " + (s.enabled ? "enabled" : "disabled") + (s.window ? ", window " + s.window : "") +
          (s.running ? ", " + s.running : "") + ". Runs " + (s.exe || "?") + (s.exeExists ? "" : " - THAT FILE DOES NOT EXIST") + "." +
          (s.recorded ? "" : " Not recorded by holocron install.");
      }
      if (s.detail) line += " " + s.detail;
      el("aAuto").textContent = line;
      const olds = rep.oldTasks || [];
      el("aAutoOld").innerHTML = olds.map((o) => "<li><span class=\"t\">PowerShell system task " + esc(o.name) + ": " +
        esc(!o.found ? "not found" : o.detail ? "unreadable (" + o.detail + ")" : o.enabled ? "ENABLED - both systems would start at logon" : "disabled") + "</span></li>").join("");
      el("aAutoOn").disabled = !s.installed;
      el("aAutoOff").disabled = !s.installed;
    } catch (err) {
      el("aAuto").textContent = err.message || String(err);
    }
  }

  async function setAutostart(on) {
    if (!on) {
      const go = await confirmAction({ title: "Disable autostart?", body: "holocron will not start at the next logon or boot until it is enabled again. What runs now keeps running.", go: "Disable" });
      if (!go) return;
    }
    const done = await post("api/admin/autostart", { enabled: on, oldTasksOk: el("aAutoOk").checked }, "aAutoNote");
    if (!done && on && /PowerShell/.test(el("aAutoNote").textContent)) el("aAutoOkWrap").classList.remove("hide");
    loadAutostart();
  }

  // ---------------------------------------------------------------- system
  // Reload is routine and harmless: no confirmation. Stop is the one action that ends recording and,
  // under holocron up, this page: it sits in the Danger zone, away from routine use, and its dialog
  // says what stops and how to start it again, and needs the word STOP typed before it enables.
  // The focus starts on Cancel; Escape cancels; the focus returns to the opener.
  const stopTyped = () => el("aStopWord").value.trim().toLowerCase() === "stop";

  function openStop() {
    const dialog = el("aStopDialog");
    el("aStopWord").value = "";
    el("aStopGo").disabled = true;
    dialog.returnValue = "";
    dialog.showModal();
    el("aStopCancel").focus();
  }

  function closedStop() {
    const go = el("aStopDialog").returnValue === "stop" && stopTyped();
    el("aStopWord").value = "";
    el("aStop").focus();
    if (go) stopHolocron();
  }

  // The About block, from each GET /api/status poll (app.js): the build of the running web app and
  // when the supervisor started.
  function status(payload) {
    if (!built || !payload) return;
    const app = payload.app || {};
    el("aAboutVersion").textContent = app.version || "unknown";
    el("aAboutPlatform").textContent = app.os && app.arch ? app.os + "/" + app.arch : "unknown";
    el("aAboutGo").textContent = app.go || "unknown";
    const started = payload.supervisor && payload.supervisor.running && payload.status && payload.status.StartedAt;
    el("aAboutStarted").textContent = started ? new Date(String(started)).toLocaleString() : "not running";
  }

  // ---------------------------------------------------------------- who is online
  let onlineRep = null;

  function span(iso, now) {
    const s = Math.max(0, Math.round((new Date(now) - new Date(iso)) / 1000));
    if (s < 90) return s + " s";
    if (s < 5400) return Math.round(s / 60) + " min";
    if (s < 172800) return Math.round(s / 3600) + " h";
    return Math.round(s / 86400) + " d";
  }
  const where = (net, peer) => (net === "local" ? "this PC" : net === "remote" ? "remote " : net === "tailnet" ? "tailnet " : net === "lan" ? "LAN " : "") + (net === "local" ? "" : peer || "-");

  function renderOnline(rep) {
    if (!rep) {
      el("aOnCount").textContent = "";
      el("aOnSigned").innerHTML = '<tr><td colspan="8">Could not read the list.</td></tr>';
      el("aOnWatch").innerHTML = "";
      return;
    }
    el("aOnCount").textContent = rep.loginRequired ? rep.signedIn.length + " signed in, " + rep.watching.length + " watching" : rep.watching.length + " watching";
    const rows = rep.signedIn.map((s) => {
      const now = s.state === "watching" ? "Watching " + s.cameras.join(", ") : s.online ? "Online" : "Not online";
      const last = (s.precise ? "" : "~") + span(s.lastActivity, rep.now) + " ago";
      return "<tr><td>" + esc(s.user) + '</td><td data-label="Role">' + esc(s.role) + '</td><td data-label="Now">' + esc(now) + '</td><td data-label="Where">' + esc(where(s.network, s.peer)) +
        '</td><td data-label="Signed in from">' + esc(s.signedFrom ? where(s.signedNet, s.signedFrom) : "-") +
        '</td><td data-label="Signed in">' + esc(span(s.since, rep.now)) + ' ago</td><td data-label="Last activity">' + esc(last) + '</td><td class="abtns"><button class="btn small danger" data-login="' + esc(s.loginId) + '" data-user="' + esc(s.user) + '">End</button></td></tr>';
    });
    el("aOnSigned").innerHTML = rows.length ? rows.join("") : '<tr><td colspan="8">' + (rep.loginRequired ? "Nobody is signed in." : "No HTTPS login listener, so there are no logins.") + "</td></tr>";
    const watch = rep.watching.map((w) => "<tr><td>" + esc(w.user) + '</td><td data-label="Camera">' + esc(w.camera) + '</td><td data-label="Stream">' + esc(w.streams) +
      '</td><td data-label="Sessions">' + w.count + '</td><td data-label="Since">' + esc(span(w.since, rep.now)) + ' ago</td><td data-label="Where">' + esc(where(w.network, w.peer)) + "</td></tr>");
    el("aOnWatch").innerHTML = watch.length ? watch.join("") : '<tr><td colspan="6">Nobody is watching.</td></tr>';
  }

  // End: closes that one login session (and its live views); the same user's other sessions stay.
  async function endLogin(button) {
    const go = await confirmAction({ title: "End this session of " + button.dataset.user + "?", body: "That sign-in and its live views end now; " + button.dataset.user + " can sign in again with the password.", go: "End session" });
    if (go && (await post("api/admin/sessions/end", { loginId: button.dataset.login }, "aEndNote"))) pollOnline();
  }

  function online(rep) {
    onlineRep = rep;
    if (built) renderOnline(rep);
  }

  // ---------------------------------------------------------------- the Dashboard's "Who's online" section
  // GET /api/admin/sessions is admin-only on the server (a viewer is refused whatever the page does) and read-only, so it is also
  // allowed on a view-only listener: every admin gets the section on the Dashboard; the full table is the Admin tab's. One request
  // every ONLINE_MS while the page is visible feeds both.
  const ONLINE_MS = 15000;
  let onlineTimer = null;
  let onlineReport = null;

  function bits(bps) {
    if (bps >= 1e6) return (bps / 1e6).toFixed(1) + " Mb/s";
    if (bps >= 1e3) return Math.round(bps / 1e3) + " kb/s";
    return Math.round(bps) + " b/s";
  }
  function bytesText(n) {
    if (n >= 1e9) return (n / 1e9).toFixed(2) + " GB";
    if (n >= 1e6) return (n / 1e6).toFixed(1) + " MB";
    if (n >= 1e3) return Math.round(n / 1e3) + " kB";
    return n + " B";
  }

  function bandwidthHTML(b) {
    const tile = (lab, val, sub) => '<div class="tile"><div class="lab">' + esc(lab) + '</div><div class="val">' + esc(val) + '</div><div class="sub">' + esc(sub) + "</div></div>";
    return tile("Receiving now", bits(b.currentBps), b.viewers + (b.viewers === 1 ? " page" : " pages") + " reporting") +
      tile("Home network", bits(b.homeBps), bytesText(b.homeBytes) + " since start") +
      tile("Tailnet", bits(b.tailnetBps || 0), bytesText(b.tailnetBytes || 0) + " since start") +
      tile("Internet", bits(b.internetBps), bytesText(b.internetBytes) + " since start") +
      tile("Total since start", bytesText(b.totalBytes), "since " + new Date(b.since).toLocaleString());
  }

  function onlineRowsHTML(rep) {
    const rows = [];
    const cell = (label, text) => '<td data-label="' + label + '">' + esc(text) + "</td>";
    for (const s of rep.signedIn || []) {
      if (!s.online) continue;
      const now = s.state === "watching" ? "Watching " + s.cameras.join(", ") : "Online";
      rows.push("<tr><td>" + esc(s.user) + "</td>" + cell("Now", now) + cell("Where", where(s.network, s.peer)) + cell("Signed in", span(s.since, rep.now) + " ago") + "</tr>");
    }
    for (const w of rep.watching || []) {
      if (w.thisPC) rows.push("<tr><td>" + esc(w.user) + "</td>" + cell("Now", "Watching " + w.camera) + cell("Where", where(w.network, w.peer)) + cell("Signed in", "-") + "</tr>");
    }
    return rows.length ? rows.join("") : '<tr><td colspan="4">Nobody is online.</td></tr>';
  }

  function renderDashOnline(rep) {
    const panel = el("onlinePanel");
    panel.classList.toggle("hide", !rep);
    if (!rep) return;
    const away = (rep.signedIn || []).filter((s) => !s.online).length;
    el("onCount").textContent = (rep.signedIn || []).filter((s) => s.online).length + (rep.watching || []).filter((w) => w.thisPC).length + " online, " + rep.watching.length + " watching" + (away ? ", " + away + " signed in, not online" : "");
    el("onBw").innerHTML = bandwidthHTML(rep.bandwidth);
    el("onRows").innerHTML = onlineRowsHTML(rep);
  }

  async function pollOnline() {
    if (document.hidden) return;
    try { onlineReport = await getJSON("api/admin/sessions"); } catch (err) { onlineReport = null; }
    renderDashOnline(onlineReport);
    online(onlineReport);
  }

  function startOnline() {
    if (onlineTimer) return;
    pollOnline();
    onlineTimer = setInterval(pollOnline, ONLINE_MS);
    document.addEventListener("visibilitychange", () => { if (!document.hidden) pollOnline(); });
  }


  // ---------------------------------------------------------------- wiring
  function build() {
    const section = document.querySelector('section[data-tab="admin"]');
    section.innerHTML = TEMPLATE;
    el("aOnSigned").onclick = (event) => { const b = event.target.closest("button[data-login]"); if (b) endLogin(b); };
    el("aUsers").onclick = (event) => { const b = event.target.closest("button[data-act]"); if (b) userAction(b); };
    el("aAddUser").onsubmit = async (event) => {
      event.preventDefault();
      const body = { username: el("aNewName").value.trim(), password: el("aNewPass").value, role: el("aNewRole").value };
      const done = await post("api/admin/users/add", body, "aAddNote");
      el("aNewPass").value = "";
      if (done) { el("aNewName").value = ""; loadUsers(); }
    };
    el("aSetPass").onsubmit = async (event) => {
      event.preventDefault();
      const body = { username: el("aPassUser").value, password: el("aPassNew").value };
      await post("api/admin/users/password", body, "aPassNote");
      el("aPassNew").value = "";
    };
    el("aCamForm").onsubmit = saveCamera;
    el("aKeys").onclick = (event) => { const b = event.target.closest("button[data-kact]"); if (b) keyAction(b); };
    el("aRotate").onsubmit = rotate;
    el("aPrune").onclick = prunePreview;
    el("aLevelForm").onsubmit = setLevel;
    el("aAutoOn").onclick = () => setAutostart(true);
    el("aAutoOff").onclick = () => setAutostart(false);
    el("aHRefresh").onclick = loadHealth;
    el("aReload").onclick = () => post("api/admin/reload", {}, "aReloadNote");
    el("aStop").onclick = openStop;
    el("aStopWord").oninput = () => (el("aStopGo").disabled = !stopTyped());
    el("aStopWord").onkeydown = (event) => {
      // Enter in the field would submit with the first button, Cancel: confirm only when typed.
      if (event.key !== "Enter") return;
      event.preventDefault();
      if (stopTyped()) el("aStopGo").click();
    };
    el("aStopDialog").onclose = closedStop;
    el("aHAuto").onchange = setHealthAuto;
    document.addEventListener("visibilitychange", () => {
      // back on the page: catch up at once when the last run is older than one interval
      if (!document.hidden && healthTimer && Date.now() - healthAt >= HEALTH_EVERY_MS) healthTick();
    });
    built = true;
  }

  function show() {
    if (!built) build();
    status(last);
    if (onlineRep) renderOnline(onlineRep);
    loadHealth();
    loadUsers();
    loadCamera();
    loadKeys();
    loadTls();
    loadArchive();
    loadLevels();
    loadAutostart();
  }

  // cameraLoginForm is a Settings camera row's two write-only login fields (app.js renders the
  // rows and handles them); stored is what the camera has now.
  function cameraLoginForm(row, i, stored, bad) {
    const has = stored === "own" || stored === "half";
    return '<div class="loginform">' +
      '<label>Camera user name<input class="' + bad + '" data-row="' + i + '" data-key="loginUser" value="' + esc(row.loginUser) +
        '" autocomplete="off" spellcheck="false" autocapitalize="off"></label>' +
      '<label>Camera password<input class="' + bad + '" type="password" autocomplete="new-password" data-row="' + i +
        '" data-key="loginPassword" value="' + esc(row.loginPassword) + '"></label>' +
      (has ? '<button class="loginbtn" data-login-clear="' + i + '">Use the shared login</button>' : "") +
      '<button class="loginbtn" data-login-cancel="' + i + '">Leave unchanged</button>' +
      '<span class="hint">' + (has
        ? "A blank field keeps what is stored. Stored values are never shown."
        : "Fill both, or leave both blank to use the shared login (Admin tab).") + "</span></div>";
  }


  // ---------------------------------------------------------------------------
  // Settings: find cameras on the network (POST /api/admin/discover, internal/web/discover.go)
  //
  // The server keeps the report and writes its changes; the page names a camera, never an address.
  // "Add" only puts a row in the camera list above: nothing is written until Save cameras.
  // ---------------------------------------------------------------------------

  let discovered = null; // the last scan's report
  let discBusy = false;  // a scan or a write is in flight

  const DISCOVER_STATE = {
    known: ["good", "Known"], moved: ["warn", "Moved"], ambiguous: ["warn", "Ambiguous"], missing: ["crit", "Missing"],
    unchecked: ["off", "Not checked"], new: ["good", "New"], open: ["off", "Not a camera"], fixed: ["good", "Address fixed"],
  };

  const deviceAddress = (d) => (d.port === 554 ? d.ip : d.ip + ":" + d.port);
  const pendingChanges = (field) => (discovered ? discovered.changes.filter((c) => c.field === field && !c.applied) : []);

  function discoverRow(state, name, address, mac, note, action) {
    const [cls, text] = DISCOVER_STATE[state] || ["off", state];
    return '<div class="drow"><div>' + chip(cls, text) + "</div><div>" + esc(name) + "</div><div>" + esc(address) +
      '</div><div class="mono">' + esc(mac || "no hardware address") + "</div><div>" + action + "</div>" +
      (note ? '<div class="dnote">' + esc(note) + "</div>" : "") + "</div>";
  }

  function renderDiscover() {
    const dirty = camerasDirty();
    const blocked = discBusy || dirty || rows === null;
    const macs = pendingChanges("MAC");
    el("discRun").disabled = discBusy;
    el("discMacs").classList.toggle("hide", macs.length === 0);
    el("discMacs").textContent = "Save hardware addresses (" + macs.length + ")";
    el("discMacs").disabled = blocked;
    if (!discovered) return;

    const cameras = discovered.cameras.map((c) => {
      const fix = c.state === "moved" && pendingChanges("IP").some((ch) => ch.camera === c.name);
      const address = c.found ? c.address + " \u2192 " + c.found
        : c.candidates ? c.address + " (answers at " + c.candidates.join(", ") + ")" : c.address;
      const note = c.state === "moved" ? "" : (c.note || "").replace("run cam discover --save-macs", "use Save hardware addresses");
      return discoverRow(c.state, c.name, address, c.mac, note, fix
        ? '<button class="btn small" type="button" data-fix="' + esc(c.name) + '" aria-label="Fix the address of ' + esc(c.name) + '"' +
          (blocked ? " disabled" : "") + ">Fix address</button>" : "");
    });
    // A camera's own device is already its row above.
    const devices = discovered.devices.map((d, i) => {
      if (d.state !== "new" && d.state !== "open") return "";
      const address = deviceAddress(d);
      const listed = (rows || []).some((row) => row.ip.trim() === address);
      const action = d.state !== "new" ? "" : listed ? '<span class="muted">In the list above</span>'
        : '<button class="btn small" type="button" data-add="' + i + '" aria-label="Add the camera at ' + esc(address) + '"' +
          (discBusy || rows === null ? " disabled" : "") + ">Add</button>";
      return discoverRow(d.state, d.suggested || "", address, d.mac, d.state === "open" ? "The port is open, but it does not speak RTSP." : "", action);
    });

    const fresh = discovered.devices.filter((d) => d.state === "new").length;
    el("discCount").textContent = fresh + (fresh === 1 ? " new device" : " new devices");
    const notes = (discovered.notes || []).map((n) => n.replace("pass --subnet", "use holocron cam discover --subnet")).concat(discovered.neighbourError
      ? ["Hardware addresses are unknown (" + discovered.neighbourError + "): moved cameras cannot be followed."] : []);
    if (!discovered.devices.length) notes.push("Nothing answered. On macOS, allow Holocron under System Settings > Privacy & Security > Local Network.");
    if (dirty && (macs.length || pendingChanges("IP").length)) notes.push("Save or discard your camera changes before fixing addresses or saving hardware addresses.");
    el("discRows").innerHTML = cameras.concat(devices).join("") + notes.map((n) => '<div class="dnote dfoot">' + esc(n) + "</div>").join("");
  }

  async function runDiscover() {
    if (viewOnly || discBusy) return;
    discBusy = true;
    const started = Date.now();
    const tick = () => note("discNote", "", "Scanning " + Math.floor((Date.now() - started) / 1000) + " s\u2026");
    tick();
    const ticker = setInterval(tick, 1000);
    renderDiscover();
    try {
      const { ok, payload } = await sendJSON("POST", "api/admin/discover", {});
      clearInterval(ticker);
      if (!ok) {
        note("discNote", "bad", payload.error || "The scan failed.");
        return;
      }
      discovered = payload.report;
      note("discNote", "good", "Scanned " + discovered.subnets.join(", ") + " in " + (discovered.durationMs / 1000).toFixed(1) + " s.");
    } catch (err) {
      note("discNote", "bad", "The server could not be reached: " + (err.message || err));
    } finally {
      clearInterval(ticker);
      discBusy = false;
      renderDiscover();
    }
  }

  // writeDiscovered is Fix address and Save hardware addresses. The camera list is inert meanwhile
  // and re-read afterwards, so a later save cannot put the old values back.
  async function writeDiscovered(path, body) {
    if (viewOnly || discBusy || camerasDirty()) return;
    discBusy = true;
    el("camPanel").inert = true;
    renderDiscover();
    try {
      const { ok, payload } = await sendJSON("POST", path, body);
      if (ok) {
        for (const done of payload.changes) {
          const change = discovered.changes.find((c) => c.camera === done.camera && c.field === done.field);
          if (change) change.applied = true;
          const camera = discovered.cameras.find((c) => c.name === done.camera);
          if (camera && done.field === "IP") Object.assign(camera, { state: "fixed", address: done.to, found: "" });
          if (camera && done.field === "MAC") camera.mac = done.to;
        }
      }
      await loadCameras();
      note("discNote", ok ? "good" : "bad", (ok ? payload.message : payload.error) || "The change failed.");
      if (ok) poll();
    } catch (err) {
      note("discNote", "bad", "The server could not be reached: " + (err.message || err));
    } finally {
      discBusy = false;
      el("camPanel").inert = viewOnly;
      renderDiscover();
    }
  }

  // addDiscovered puts a new device in the camera list as an unsaved row with its login fields open.
  function addDiscovered(device) {
    const row = { originalName: "", name: device.suggested, ip: deviceAddress(device), quality: "stream1", record: false,
      mac: device.mac, loginUser: "", loginPassword: "", loginClear: false };
    rows.push(row);
    openLogins.add(row);
    rowErrors = [];
    renderCameraRows();
    note("camNote", "", "Added " + row.name + ". Check the stream, type its login (blank uses the shared one), turn Record on, then Save cameras.");
    const field = el("setRows").querySelector('input[data-row="' + (rows.length - 1) + '"][data-key="loginUser"]');
    if (field) field.focus();
  }

  el("discoverPanel").innerHTML = `
  <div class="panel" style="margin-bottom:16px">
    <header><h2>Find cameras on the network</h2><span class="muted" id="discCount"></span></header>
    <div class="formfoot">
      <p class="muted disc-help">Scans your home network for devices that answer on the RTSP port. The scan cannot learn a camera's stream name or login: check the stream and type the login when you add one.</p>
      <div class="actions">
        <button class="btn" id="discRun" type="button">Discover</button>
        <button class="btn hide" id="discMacs" type="button">Save hardware addresses</button>
      </div>
      <div id="discNote" class="formnote" role="status" aria-live="polite"></div>
    </div>
    <div id="discRows"></div>
  </div>`;

  el("discRun").onclick = runDiscover;
  el("discMacs").onclick = () => writeDiscovered("api/admin/discover/macs", {});
  el("discRows").onclick = (event) => {
    const button = event.target.closest("button");
    if (!button) return;
    if (button.dataset.fix !== undefined) writeDiscovered("api/admin/discover/fix", { camera: button.dataset.fix });
    if (button.dataset.add !== undefined) addDiscovered(discovered.devices[Number(button.dataset.add)]);
  };

  window.Admin = { show, status, online, startOnline };
  window.Admin.cameraLoginForm = cameraLoginForm;
  window.Admin.renderDiscover = renderDiscover;
})();
