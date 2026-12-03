# Orbit Notes

Orbit Notes is a vault of Markdown notes and files that lives in a plain folder on each PC, stays in sync between
paired PCs, and that people (dashboard, phones) and AI agents (MCP) read and write. It is Obsidian compatible: open
the same folder in Obsidian and everything works both ways.

## 1. The vault

- Default folder: `Documents/Orbit Vault` (Settings → Notes changes it). A new vault starts with `Welcome.md`,
  `Inbox/`, `Files/` and `Databases/`.
- Notes are `.md` files. Optional YAML front matter holds **properties**; `tags` there and `#tags` in the text are
  tags (`#a/b` is nested; `tag:a` also matches `a/b`). `[[Note]]`, `[[Folder/Note|label]]`, `![[image.png]]` and
  relative `[text](Note.md)` are links; backlinks are computed.
- Any other file (images, PDFs, zips…) is a **file**. `Files/` is the shared drive: anything put there is on every
  paired PC.
- Names starting with `.` (`.orbit`, `.obsidian`, `.trash`, `.git`) are never listed, searched or synced. Deleting
  moves to `.trash/<date time>/…`.
- Paths are `/`-separated and relative to the vault. Windows-unsafe names are refused.

## 2. Databases

A database is a folder with `_database.json`:

```json
{ "name": "Tasks", "description": "…", "fields": [
  { "name": "status", "type": "select", "options": ["todo", "doing", "done"] },
  { "name": "due", "type": "date" }, { "name": "priority", "type": "number" } ] }
```

Field types: `text`, `number`, `date` (`2026-11-14` or `2026-11-14T09:30`), `checkbox`, `select`, `multi` (a list),
`url`. Each row is a note directly in the folder (names starting with `_` aren't rows): its properties are the
fields, its body is the row's page, its title is the note's title. `title`, `path` and `mtime` are built-in fields.

Queries: `where` is a list of `{field, op, value}` (all must match). Ops: `eq`, `ne`, `gt`, `gte`, `lt`, `lte`
(numbers numerically, dates and text as text), `contains` (text contains / list holds), `in` (value is a list),
`exists`, `empty`. `sort` is a list of `{field, desc}` (default: newest first). `text` also requires words to appear.
`limit` ≤ 1000 (default 100). A query works on any folder, database or not.

## 3. HTTP API

Two mounts with the same handlers:

- `/api/vault/…` — the dashboard on this PC, and paired devices holding the **files** permission (`allow`; `ask`
  isn't prompted for background work: such devices get 403).
- `/api/x/v1/vault/…` — Orbit's MCP server (`Orbit mcp`, docs/PROTOCOL.md 40) with its token: reads and writes.

Paths go in the `path` query parameter (URL-encoded). Errors are `{"error": "…"}` with 400 (bad path / input), 404,
409 (`ifHash` mismatch, or the name is taken), 413 (too big).

| Method | Path | Body | Answer |
|---|---|---|---|
| GET | `/api/vault` | | `{root, id, notes, files, folders, bytes, sync: {on, peers: [{id, name, lastSync, lastError, pending}]}}` |
| GET | `/api/vault/tree` | | `{entries: [{path, kind: note\|file\|folder, size, mtime, title, tags}]}` sorted by path |
| GET | `/api/vault/note?path=` | | Note: `{path, title, content, props, propOrder, tags, links: [{target, path}], backlinks: [{path, title}], hash, size, mtime}` |
| PUT | `/api/vault/note?path=` | `{content, ifHash?}` | Note. `ifHash`: `""` overwrite, `"new"` must not exist, else the hash read (409 if changed) |
| POST | `/api/vault/append?path=` | `{text}` | Note (created if missing) |
| PATCH | `/api/vault/props?path=` | `{props, body?, ifHash?}` | Note. `props` merge into front matter; `null` removes a key; `body` replaces the text under the front matter |
| POST | `/api/vault/folder?path=` | | `{ok}` |
| POST | `/api/vault/move` | `{from, to}` | `{ok}` (path-style links to moved notes are rewritten) |
| DELETE | `/api/vault/entry?path=` | | `{ok}` (to `.trash`) |
| GET | `/api/vault/search?q=&limit=&notes=1` | | `{hits: [{path, kind, title, score, snippet, tags, mtime}]}`. Query: words (prefix match), `"phrase"`, `-word`, `tag:x` / `#x`, `in:folder` / `path:folder` |
| GET | `/api/vault/tags` | | `{tags: [{tag, count}]}` |
| GET | `/api/vault/recent?limit=` | | `{hits}` newest notes first |
| GET | `/api/vault/file?path=&download=1` | | the bytes (`Content-Type` from the extension; `download=1` → attachment). Images, PDFs, audio, video, text show inline |
| PUT | `/api/vault/file?path=&ifNew=1` | raw bytes (≤ 512 MB) | Entry. `ifNew=1` → 409 if taken |
| POST | `/api/vault/upload?folder=` | raw bytes, header `X-Orbit-Name: <url-encoded file name or relative path>` | Entry, at a free name in `folder` (default `Files`). A relative path (`Trip/day 1.md`) keeps its folders: bulk import of a folder = one upload per file |
| POST | `/api/vault/import?folder=` | a `.zip` (≤ 512 MB) | `{folder, imported, databases, skipped: [{path, reason}]}`. Bulk import: every entry lands under `folder` (default `Imported/<zip time>`), never over an existing file. Notion exports are cleaned up (the 32-hex ids in names and links go) and each Notion database (CSV + row pages) becomes an Orbit database (`databases` counts them); Obsidian vaults work as they are (`.obsidian/` is skipped) |
| GET | `/api/vault/dbs` | | `{dbs: [{path, name, description, fields, rows}]}` |
| POST | `/api/vault/dbs` | `{path, name, description?, fields}` | DB (creates or updates the schema) |
| POST | `/api/vault/query` | `{path, where?, sort?, limit?, text?}` | `{db?: DB, rows: [{path, title, props, mtime, hash}]}` |
| POST | `/api/vault/rows` | `{db, title, props?, body?}` | Note (the new row) |
| GET | `/api/vault/settings` | | `{dir, defaultDir, sync}` (dashboard only) |
| PUT | `/api/vault/settings` | `{dir?, sync?}` | same (dashboard only) |
| POST | `/api/vault/sync` | | `{ok}` sync with every peer now (dashboard only) |

PC ↔ PC sync only (a paired PC's token, files permission):

| GET | `/api/vault/sync/manifest` | | `{vault, etag, files: [{path, hash, size, mtime}]}` (`If-None-Match: <etag>` → 304) |
| POST | `/api/vault/sync/poke` | | `{ok}` "my vault changed": the receiver pulls from the sender soon |

Live updates: the dashboard's event stream sends `{"type":"vault"}` (no body) whenever the vault changed (local
writes, sync, edits made outside Orbit when noticed); the dashboard refetches what it shows.

## 4. Sync between PCs

Every PC pulls from every paired, online PC running Orbit with Notes: every 20 s, and within ~2 s of a peer's poke
(sent after each change made through Orbit). For each path it compares its own hash (L), the peer's (R) and the base
(B: both sides' hash after their last sync, kept per vault id + peer + peer's vault id in Orbit's data folder):

- L = R: in sync. R = B: only this side changed; the peer pulls it. L = B: the peer changed it: download it (or
  trash ours if the peer deleted it).
- Both changed: an edit beats a delete; between two edits the newer modification time wins (ties: the larger hash),
  and the losing version is kept on the side that had it as `name (conflict <date> <device>).md`. Both sides reach
  the same decision independently.
- Downloads are verified against their hash before they replace anything, and nothing is replaced if the local file
  changed since the plan was made. A pull that would trash more than half of a vault (over 20 files) is refused.
- A new or different vault folder has a new id, so it starts with an empty base: the first sync merges, it never
  deletes.

Sync is per PC (Settings → Notes → "Sync with my PCs", on by default). A PC only pulls from (and pokes) paired PCs
whose `files` permission on it is allow: set a PC to deny or ask and its notes are no longer merged into this vault.

Phones keep an offline copy of the notes (`.md` files, and other files on demand) from whichever paired PC is
online — every PC holds the same vault. They read and search offline; edits made offline are sent with the hash they
started from when a PC is reachable, and an edit that meets a newer version on the PC is saved next to it as a
conflict copy (never lost, never overwriting).

## 5. AI agents (MCP)

`Orbit mcp` (see README) offers, besides notify / island:

- `notes_search` (query, limit) — ranked hits with snippets
- `notes_read` (path) — the note with properties, links and backlinks
- `notes_write` (path, content, mode: create | overwrite | append) — `create` fails if the path is taken
- `notes_list` (folder, recursive) — entries
- `notes_move` (from, to), `notes_delete` (path)
- `notes_update_props` (path, props) — merge properties
- `db_list`, `db_create` (path, name, fields), `db_query` (path, where, sort, limit, text), `db_add_row` (db, title,
  props, body), `db_update_row` (path, props, body)
- `files_put` (local path → vault path), `files_get` (vault path → local path): share files with every paired PC
  (`files_put` and `notes_import` follow links first and refuse what is then in a "." folder, in Orbit's own
  folders, in `~/.ssh`, or in the per-user application folders: AppData on Windows, `~/Library` on a Mac, the OS
  config and cache folders. The temporary folder is allowed.)
- `notes_import` (local folder or .zip → vault folder): bulk import (an Obsidian vault, a Notion export, a folder of files)

The first call of any tool asks Orbit to connect (an "Orbit MCP" approval in Orbit, once; Revoke in Settings → Notes
→ For AI agents). Agents with file access can also read and write the vault folder directly; Orbit picks changes up by itself.

**Agents on other machines** (PROTOCOL 46): `orbit mcp --remote <pc>` on a server or VM of the same tailnet uses this
vault through the PC only when that machine's *Orbit Notes* switch is on (Settings → Notes → For AI agents → Agents
on other machines); its messages land in the same Agent inbox, named by the machine. `files_put` there reads files of
that machine, not the PC.

## 6. Agent messages: alerts, questions, reports, "call me"

Beyond `notify`, agents (through Orbit's MCP server, docs/PROTOCOL.md 40) can:

- **alert** — an important message (Markdown body, level info/success/warn/error): a toast, an island card with
  Open, and with `devices: "all"` an alert on every paired device. The dashboard comes up over everything only with
  "Open alerts and calls over everything" (off by default).
- **question** — the same, with up to 6 answer buttons and/or a text box (`allowText`; always on without options).
  It never opens a window: an urgent sticky island card (the first two answers and Open) and a toast until it is
  answered or expires.
- **Titles stay short**: a title over 90 characters becomes its first sentence (or its words up to the limit with
  "…") and the full text leads the body, so nothing overflows the island card or the phone's call screen. The MCP
  tools tell agents to keep the question / title to one short line and put the context in `details`. The agent waits for the answer (any device); questions expire
  (default 10 min, at most 24 h).
- **report** — a completion report (Markdown, ≤ 64 KB): a toast, an inbox entry, and a note in
  `Agents/Reports/<date time> <title>.md` (front matter: agent, device, status, created, tag `agent-report`), so it
  reaches every PC and phone through Notes.
- **calls**: an agent either messages (a **question**) or calls with it. A call can start with the question
  (`POST /api/x/v1/agent/messages` with `call: true, reason?`) or ring about an earlier one that went unanswered
  (`POST /api/x/v1/agent/messages/{id}/call` `{priority?, reason?}`). `priority` defaults to true in both (4.8): every
  call is a priority call unless the agent sends `priority: false` or the user switched "Calls break through" off.
  Orbit refuses otherwise (409, with the reason and when the next ring is possible). Rules:
  - a call: any time, right away; once per question; at most 2 calls in 10 min and 4 an hour (all agents together).
  - **alarm mode** (bypass, opt-in): every call is an alarm and an unanswered question may ring again every 2 min
    while the user is away (no input for 2 min); these re-rings don't count against the limits. Each ring keeps the
    question open 30 more minutes.
  Settings → Notes → For AI agents: "Agents can call me", "Calls break through" (on by default) and "Alarm mode
  (bypass)" (off by default).
  - **normal call** (`priority: false`, or "Calls break through" off): respects Silent / DND / Focus. Phones show a full-screen incoming call and ring with the ringtone unless
    the phone is silent or in DND (then a quiet notification); this PC shows an urgent "Calling your phones" island
    card and a toast (none during Focus or DND here; the dashboard only with "Open alerts and calls over
    everything").
  - **priority call** (the default): phones ring at alarm volume through Silent and DND, full screen on the lock
    screen; this PC shows its card even in Focus.
  - Phones get `agent_call` `{id, pc, pcName, agent, title, body, reason, options, allowText, priority, alarm, ring,
    expires}` (a higher `ring` of the same id rings again) and
    `agent_call_end` `{id, state}` when it's answered, dismissed or expired (any device). The answer goes to the PC that
    owns the message (`POST /api/agent/messages/{id}/answer`).

The **Agent inbox** lists every message (newest first, 300 kept) to reopen, answer or dismiss. On top, **Running
now** lists the agent sessions Orbit hears from through hooks or MCP. Agents can also reach Orbit with no MCP setup
through their own hooks (`Orbit hook`: Claude Code, Codex): a short status when a session finishes or needs you, and
tool permission requests as questions with Allow once / Deny / Allow for this session / Ask in terminal
(docs/PROTOCOL.md 42).

**Quiet hours, pause, gaming mode and mute** (Settings → Notes → For AI agents; per PC, not synced). The user decides when
agents may show things:

- **Quiet hours** (daily, default 22:00 to 07:00 on this PC's clock; "to" earlier than "from" = past midnight) and
  **Pause** (once: "1 hour", "Until tomorrow 8:00", at most 7 days; Resume ends it). While either is on, a message is
  *hushed*: it is stored and the `agentmsg` event goes out, so the inbox and its unread badge update, but there is no
  toast, no island card, no full page, and nothing is sent to other devices. Phones stay quiet because this PC is
  the one that passes agent messages on to them.
- **Gaming mode**: by hand ("On for 3 h", at most 12 h; Turn off ends it) or by itself while a full-screen game or
  app runs on this PC ("Gaming mode during full-screen games", Windows: `SHQueryUserNotificationState` busy or
  Direct3D full screen; looked at again every minute). Hushed like a quiet time; only a priority call rings.
- **Priority calls get through quiet time** (on by default): off = in quiet hours, a pause or gaming mode nothing
  rings, not even a priority call (409 "…not even priority ones").
- **Muted agents**: a list of names (at most 32, 64 characters each, compared without case). An agent is muted when
  the name it shows (`agent`) or "Orbit MCP" (every agent) is on the list. Its messages are hushed for good.
- **Open alerts and calls over everything** (off by default): on = an alert or a call also brings the dashboard up
  over everything. Off, they show their toast and island card (with Open) and reach other devices. Questions never
  open a window by themselves.
- The agents' plain notifications and island cards (`/api/x/v1/notify`, `/api/x/v1/island/{card}`) are hushed the
  same way: the notification is only kept in Orbit's list, the card is not shown.
- The answer says so: a hushed post answers 200 as usual with `"quiet": true` and, for a quiet time, `"until"` (RFC
  3339: when it ends; none for a muted agent). The stored AgentMsg keeps both.
- Calls: in a quiet time a normal call is refused, also in alarm mode (409: "Quiet hours until 07:00. The question
  is in the inbox; they will see it then."); a question posted with `call: true` and `priority: false` is stored
  without the call and answers 200 with `quiet`. A priority call (the default) breaks through a quiet time unless
  "Priority calls get through quiet time" is off. A muted agent's calls never ring, priority or not (409 "<name> is
  muted in Orbit").
- When the quiet time ends (the hours end, the pause runs out, or the user resumes) and hushed messages are still
  unread: one island card and one toast, "N messages from agents while quiet", with Open (the inbox; dashboard
  intent `agent:inbox`). Muted agents are never counted. One timer, armed by the first hushed message; the count
  is kept in memory, so it is lost when Orbit restarts (the inbox badge still shows them).
- The MCP tools pass it on in one sentence ("Quiet hours until 07:00: stored in the inbox, the user will see it
  then."). `ask` and `call_me` then answer at once with the question's id instead of waiting, and `reach_me` never
  switches to another channel to get through. `notify` and `island` send the agent's name (`agent`) so that muting
  it covers them too.

| Method | Path | Body | Answer |
|---|---|---|---|
| POST | `/api/x/v1/agent/messages` | `{kind: alert\|question\|report, title, body?, level?, options?, allowText?, timeout? (s), devices?: here\|all, save?, agent?, call? (questions), reason?}` | AgentMsg (409 + reason when the call isn't allowed) |
| POST | `/api/x/v1/agent/messages/{id}/call` | `{priority?, reason?}` | AgentMsg (409 + reason when a call isn't allowed yet) |
| GET | `/api/x/v1/agent/messages/{id}?wait=<s ≤ 25>` | | AgentMsg; while a question is open, waits for it to change. Only for messages Orbit's MCP server posted: this route and `/call` answer 404 for any other message |
| GET | `/api/agent/messages` | | `{messages: [AgentMsg newest first], unread}` (dashboard, devices with `notify`) |
| POST | `/api/agent/messages/{id}/answer` | `{answer}` | AgentMsg (409 if not open or not one of the options) |
| POST | `/api/agent/messages/{id}/dismiss` | | AgentMsg |
| POST | `/api/agent/messages/read` | `{ids?}` (none = all) | `{ok}` |
| DELETE | `/api/agent/messages/{id}` | | `{ok}` |

AgentMsg: `{id, kind, agent, title, body, level, options, allowText, urgent, call: ""|call|priority, callReason, calledAt, rangAt, rings, alarm, state: open|answered|dismissed|expired|done,
answer, answeredBy, answeredAt, expires, note, device, created, read, quiet, until, quietCall, session, tool}`
(`session`, `tool`: permission requests from `Orbit hook`, PROTOCOL 42). Live: event `agentmsg` (data: the AgentMsg,
or none after bulk changes). Dashboard intent `agent:<id>` (toast / island "Open") = show that message full page
(an unknown id, like `agent:inbox`, opens the inbox). A message with `quiet` never comes up by itself.

MCP tools: `alert` (title, message, level, devices), `ask` (question, details, options, allow_text,
timeout_minutes; waits, returns the answer, or an id for `get_answer` if the client's tool timeout comes first),
`get_answer` (id, wait), `report` (title, summary, status), `call_me` (question_id or question/details/options,
reason, priority (default true): calls with a new question or rings about an unanswered one, then waits like `ask`).
When Forge is installed and "Questions from AI agents" is auto, `ask` is not listed and questions go through Forge's
`ask` (docs/PROTOCOL.md 40).

Settings: `GET/PUT /api/agent/settings` (dashboard) `{calls: bool, priority: bool, bypass: bool, questions:
"auto"|"orbit", quiet: {hours: bool, from: "22:00", to: "07:00", until?: RFC 3339}, muted: [name…], fullPage: bool,
quietPriority: bool, gaming: {auto?: bool, on?: bool, hours?: number}}` (PUT `gaming.on: true` = on for `hours`,
default 3, at most 12; `on: false` = off now). PUT:
absent members stay as they are; `quiet` replaces the hours and the pause together (no `until` = not paused); 400
for a time that isn't `HH:MM`, equal times with the hours on, a pause more than 7 days ahead, more than 32 muted
names or one over 64 characters. GET and the PUT answer add, read-only: `quietNow` (bool), `quietUntil` (RFC 3339,
while quiet), `gaming` `{auto, on, until?}`, `gamingNow` (by hand or a game running) and `known` (the agents that
wrote, newest first, at most 20: the names Settings offers to mute). Stored as config `agents` `{quiet, muted,
gaming: {auto, until}, fullPage, quietPriorityOff, questions}` ("" = auto).

## 7. Google Drive

With Google Drive for desktop signed in, Settings → Notes → **Store in Google Drive** copies the vault into
`My Drive/Orbit Vault` (nothing there is overwritten: a file that differs is kept beside it as a conflict copy; the
old folder stays as a copy) and uses it from then on. Drive backs it up, keeps version history, and AI apps with a
Google Drive connector (Claude, ChatGPT, Gemini, Claude routines) can read it. Do the same on each PC: PCs whose vault
is the same Drive folder share one vault id, and Orbit's own sync skips them ("Same Google Drive folder"); PCs that
don't use Drive still sync with them through Orbit.

`POST /api/vault/relocate {drive: true}` or `{dir}` (dashboard) → `{dir, copied, same, conflicts, failed}`.
`GET /api/vault/settings` adds `drive` (the "My Drive" folder found, "" = none) and `inDrive`.

On Windows, a vault in Documents can be blocked by "Controlled folder access"; Orbit then uses `<home>/Orbit Vault`.
