<p align="center"><img src="internal/web/static/favicon.svg" alt="Shinkansen" width="128"></p>

# Shinkansen

A Go port of [lichess-bot](https://github.com/lichess-bot-devs/lichess-bot) with a built-in web control panel.
One process runs any number of Lichess bots. You log in from a browser to start and stop them,
configure engines, send challenges and watch games live.

## Quick start

```bash
go build -o shinkansen ./cmd/shinkansen
./shinkansen                      # panel on http://127.0.0.1:8080, data in ./data
```

On first launch a random admin password is printed **once**. To choose your own, set
`SHINKANSEN_ADMIN_PASSWORD` the first time you start it. Use `-reset-password` to generate a new one.

Then, in the panel:

1. **+ New bot**, then paste a Lichess API token with the `bot:play` scope (or paste a whole lichess-bot `config.yml`). Add the `tournament:write` scope too if the bot should join its teams' arenas (Matchmaking tab → Team tournaments). The bot's teams are looked up from lichess; there is no need to list them. The Overview's **Upcoming tournaments** lists those arenas, with a button to join or leave each, and **Join a team** has the bot join a lichess team (this needs the `team:write` scope).
2. **Settings → Check account.** If the account isn't a BOT yet, upgrade it there. The upgrade is permanent.
3. **Engine → Choose engine binary…**: browse the server's filesystem and pick the binary. The directory, file name and protocol (UCI or XBoard) are filled in automatically, and the **Engine options** panel reads every option the engine advertises and shows it as a switch, slider, dropdown or text box, along with the engine's default. Only values you change are saved, and per-game options such as `UCI_Chess960` are set automatically. Pondering is on by default.
4. **▶ Start.**

The panel also works on phones and tablets: the bot list opens from the ☰ button, and move lag is in the account
menu. The panel listens on localhost only, so to open it from a phone see [HTTPS with Caddy](#https-with-caddy).

| Flag | Default | |
|---|---|---|
| `-listen` | `127.0.0.1:8080` | panel address |
| `-data` | `./data` | configs, game history, login, sessions |
| `-import file.yml` | | import a lichess-bot config as a new bot |
| `-tls-cert` / `-tls-key` | | serve HTTPS |
| `-no-autostart` | | don't start bots marked `auto_start` |
| `-reset-password` | | print a new admin password |

Ctrl-C finishes running games first. Press it a second time to quit immediately.

## Running on a Linux server

[deploy/shinkansen.service](deploy/shinkansen.service) is a systemd unit that starts shinkansen on boot and
restarts it if it crashes. Install steps are at the top of the file. Mark bots **auto_start** (Settings tab)
so they come back on their own after a restart. To reach the panel, use an SSH tunnel
(`ssh -L 8080:127.0.0.1:8080 you@server`) or HTTPS through Caddy.

### HTTPS with Caddy

[deploy/Caddyfile](deploy/Caddyfile) serves the panel on your own domain with an automatic Let's Encrypt
certificate. Point a DNS record at the server, open ports 80 and 443, replace `bot.example.com` with your
domain, copy the file to `/etc/caddy/Caddyfile` and run `sudo systemctl reload caddy`.

shinkansen must run with `-behind-proxy` (the systemd unit already passes it). It then takes the visitor's
address from `X-Forwarded-For` for login rate limiting and marks the login cookie `Secure`. Those headers are
only trusted on connections from localhost, so keep `-listen 127.0.0.1:8080`.

## Sharing threads between games

On a machine with few cores, turn on **Share engine threads between games** (user menu → Server settings).
The machine's threads are then split between all games being played, across every bot: one game searches
with all of them, two games get half each, three a third each, and so on, never less than one. The split is
redone whenever a game starts or ends, and each engine is sent a new `Threads` value mid-game: at once if it
is idle or pondering (the ponder search is restarted). An engine thinking about its move is stopped and
restarted with the rest of its clock when it has to give threads up, so a fast game that starts beside a long
think gets its share right away; with under 10 s left, or to get more threads, it plays its move first. While
sharing is on it replaces the `Threads` value in each bot's engine options. **Threads to share** defaults to
every CPU core; set it lower to leave cores free. Only UCI engines with a `Threads` option take part; any
other engine is counted as using one thread.

## Fast games and lichess's request limit

After a burst of quick requests, lichess takes only one every 300 ms from a server's address and holds the
rest, while the clock of the bot whose move is held runs. All bots on a server share that allowance, so
shinkansen queues their requests together once it sees moves being held:

- Moves go out one at a time, just off lichess's 300 ms grid, the bot with the least time first. Waiting
  counts too, so no bot is passed over for good. The queue ends when the allowance has had time to refill;
  while lichess holds nothing, moves are never delayed.
- Chat, ratings, opponent lookups and other requests that can wait go after moves. During a fast game (a
  minute or less a side, no increment) they also wait, up to 10 seconds each, until there is allowance to spare.
- `move_pacing` (default 310) is the spacing in ms for a bot's moves; 0 lets them skip the queue.

Lichess connections can also go dead without closing. One that brings nothing for 3 seconds is pinged, and
replaced if no answer comes in 3 more. A move not answered in a second (2.5 while lichess is holding requests)
is sent again on a new connection, up to three times, and the first copy lichess takes counts.

The queue shares the allowance out but cannot add to it, so by default the bots play **one fast game at a
time** (user menu → Server settings). While one is on, they offer and accept only slower games, and challenges
to fast ones wait in the queue. Arena games, and challenges you send or accept by hand, are allowed through.

## Scheduled tournaments

The **Tournaments** page (top bar) creates lichess tournaments on a schedule: Arena or Swiss, daily, on chosen
weekdays, monthly, or once on a date, at a time in the time zone you pick. Add a lichess API token with the
`tournament:write` scope there first; it is separate from the bots' tokens, and its account is the tournaments'
creator. A Swiss needs a team that account may create tournaments for.

A schedule's name may hold variables, filled in for each tournament: `{date}` (12-31-26), `{weekday}`, `{month}`,
`{day}`, `{year}`, `{time}`, `{clock}` (3+2), `{speed}` (Blitz) and `{variant}`. So `{speed} {clock} {date}` names a
tournament "Blitz 3+2 12-31-26". Dates are the schedule's time zone's, and the name must fit lichess's 30 characters
once filled in.

Each tournament is created some time ahead of its start (two days by default) so players can find it, and shinkansen
must be running at some point in that window: a start it was down for is skipped, not made up. If lichess refuses
one, the reason is shown on the schedule and it is tried again later. Lichess allows about 12 new tournaments per
day. Changing or deleting a schedule leaves the tournaments it already created as they are. A tournament you delete on
lichess drops off the schedule's list within a few minutes and is not created again, unless the schedule has
"Create again if deleted on lichess" ticked. Schedules and the token
are kept in `data/schedules.json` (`0600`).

## Game history

The **Game history** page (top bar) lists every bot's games together, newest first, with games in progress on top.
Filter by bot, result, time control, period, rated or casual and color, or search for an opponent, an opening or a
game ID; the win, draw and loss counts follow the filters. Each bot's own **Game history** tab lists its games alone.

## Loss reports

Every lost game leaves a JSON report in `data/losses/<bot>/` (`<ended>_<game>.json`, with one summary line per
report in `index.jsonl`), made to be handed to a person or an agent to work out why the game was lost.

The **Loss reports** tab lists them (one bot's, or **All bots**) with their diagnosis. For each report:
**Copy for agent** puts a prompt and the whole report on the clipboard to paste into Claude, ChatGPT or another
agent; **Copy compact** does the same with the bulkiest parts trimmed (raw telemetry lines, engine options, chat,
debug log; the last 6 iterations per search), for smaller context windows; **Copy file prompt** copies a prompt
naming the report's file, for an agent that can read the server's disk (Claude Code). Select several reports to
copy them together, compact, or **Copy summaries** to have an agent look for patterns across many losses. The
size of each report is shown in KB and approximate tokens. Lost games in **Game history** also link to their
report. A report holds:

- **diagnosis**: a first reading (termination, lowest clock, lag, slowest moves, eval drops and whether the
  reply was expected, engine book use, searches past the engine's hard time limit, shallow searches);
- **plies**: every move with the FEN it was played in, clocks before and after, where the time went (prep,
  search, send, lag), the engine's limits, eval, depth, PV and depth-by-depth iterations, ponder hits, and the
  engine's telemetry (Esper: own book move and book, time budget and how its time manager moved, root moves);
- the move we were choosing when the game ended, if any; the game's log including engine output; the engine,
  play and server settings; a PGN; and lichess's own export of the game (its clocks per move).

The trace is checkpointed to `data/losses/<bot>/inprogress/` while a game is played, so a game shinkansen
restarted or crashed in still gets a whole report, and a game that was lost while it was down is reported at
the next start. A runner that crashes or gives up mid-game also writes an `_incomplete` report.

### Game log

With **Settings → Log every game** on (`log_games`, on by default), every finished game, won, drawn or lost,
leaves the same report in `data/games/<bot>/` (aborted games are not logged). To keep the log small, these
reports are stored compact, as **Copy compact** trims them: no raw telemetry lines, engine options, chat or
debug log lines, and the last 6 iterations per search. Tick **All games** in the
**Loss reports** tab to list them, with the same copy, view and download actions; every game in **Game
history** then links to its report. A lost game has both its full loss report and its compact entry in the game log.

**Export PGN** (in **Game history**, and in the **Loss reports** tab with **All games** ticked) downloads every
logged game as one PGN, oldest first, from `data/games/<bot>/games.pgn`; with **All bots** ticked, every bot's.
The PGN has the engine's eval (`[%eval]`, on our moves) and the clocks (`[%clk]`) as comments, as lichess
writes them, and says which moves came from a book or an online source. Variants shinkansen keeps no board
for have a report but no PGN.


Anyone who can log in can make the server run any executable, because the engine path is configurable.
The panel binds to localhost by default. To reach it remotely, put it behind TLS (`-tls-cert`/`-tls-key`
or a reverse proxy) and use a strong password. Other protections:

- Passwords are stored with bcrypt.
- Session tokens are stored hashed. Cookies are HttpOnly and SameSite=Strict.
- Every state-changing request needs a custom header, which blocks CSRF.
- Repeated failed logins trigger a lockout.
- Lichess tokens are stored `0600` and masked in the UI and API.

## What's ported from lichess-bot

- **Event and game streams** reconnect with back-off. Games already in progress, and challenges already
  pending, are picked up on start. Lichess rate limits (429) are respected per endpoint.
- **Challenges:** filtering by variant, time control, base/increment/days, rated/casual, bots or humans,
  block and allow lists, recent-bot-challenge limits and games per opponent. Declines send the proper
  Lichess reason. Queued challenges are ordered `best` or `first`, with a human/bot preference, and
  accepted up to `concurrency`.
- **Engines:**
  - UCI, including pondering with `ponderhit`, `UCI_Variant`, `UCI_Chess960`, `searchmoves`, and the
    `go_commands` movetime/depth/nodes overrides.
  - XBoard/CECP v2: features, options, `setboard`, `usermove`, SAN engines, variants.
  - **homemade** engines, written in Go and registered with `engine.RegisterHomemade`. Built in:
    `RandomMove`, `Alphabetical`, `FirstMove`, `MaterialSearch`.
- **Move sources, in order:**
  1. Polyglot books (several per variant; weighted, uniform or best selection; min weight; max depth).
  2. Online endgame tablebase (Lichess or ChessDB; `best`, or `suggest` restricted via `searchmoves`).
  3. ChessDB, Lichess cloud eval, and the Lichess opening explorer (masters, lichess or player), with
     `min_time`, `max_out_of_book_moves`, `max_retries` and `max_depth`.
  4. The engine.
- **Draws and resignation:** score-window draw offers and resignations, tablebase-based resign/draw, and
  accepting the opponent's draw offer when the draw criteria hold.
- **Games:**
  - Abort when the opponent doesn't move (`abort_time`; `!wait` extends it).
  - Takeback handling (`max_takebacks_accepted`).
  - Claiming victory when the opponent leaves.
  - `fake_think_time`, `rate_limiting_delay`, `move_overhead`.
  - Correspondence: disconnecting while waiting and periodic check-ins.
- **Chat:** `!help` (or `!help <command>`), `!wait`, `!name`, `!eval` and `!pv` (spectators only),
  `!opening`, `!clock`, `!move`, `!ratings`, `!record`, `!h2h`, `!uptime`, `!lag`, `!queue`, `!fortune`,
  `!coin`, `!gg`, `!howto`, plus hello and goodbye greetings for players and spectators (no hello
  in games of a minute or less without increment, where it would slow the first moves). Long replies
  are split to fit lichess's 140-character chat limit.
- **Matchmaking:**
  - Challenges random online bots after `challenge_timeout` idle minutes.
  - Variant, time and mode selection.
  - Rating range, difference limit and high/low preference.
  - Block lists and TOS filter.
  - `coarse`/`fine` filters after a decline.
  - Unanswered challenges are cancelled.
- **PGN saving** (`pgn_directory`, grouped by `game`, `opponent` or `all`) using Lichess's export.

The config format is lichess-bot's `config.yml` (edit it raw in the **YAML** tab), plus `name` and `auto_start`.

### Not ported yet

- Local Syzygy/Gaviota probing (`lichess_bot_tbs`). Use the online tablebase, or give the engine
  `SyzygyPath`.
- `matchmaking.overrides`.
- Engine evaluation comments inside saved PGNs.
- Opening books, online sources and the live board need a real move generator, which here covers
  standard chess and From Position only. Variant games (including Chess960) still play through the
  engine; they just skip those features.

## Layout

```
cmd/shinkansen     entry point: flags, login bootstrap, signals
internal/config    lichess-bot compatible config + defaults/validation
internal/lichess   Bot API client (NDJSON streams, rate limits)
internal/engine    UCI / XBoard / homemade engines
internal/book      Polyglot reader (hash verified against the spec)
internal/bot       bot runtime: challenges, games, sources, chat, matchmaking
internal/schedule  tournament scheduler
internal/store     data dir persistence
internal/web       JSON API + SSE + embedded single-page UI
```

`go test ./...` plays full games against a fake Lichess server, using a homemade engine and, if it's
installed, Stockfish with pondering.
