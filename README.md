# Shift Roster &amp; Adherence for Micro-BPO

A free, single-binary tool for small Philippine BPO and virtual-assistant shops. Build 24x7 rosters **in the time zones your clients buy hours in**, measure what actually happened against them, and count the **night-differential and overtime minutes payroll needs** — with the overnight arithmetic done properly.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes no outbound network call of any kind.

**Explainer and worked example:** <https://sreenivas-sadhu-prabhakara.github.io/shift-roster-adherence-micro-bpo/>

## What it does

A small BPO sells hours in its clients' time and works them in Manila. The roster lives in a spreadsheet, the clock-ins live somewhere else, and twice a year a client's clocks move and nobody notices for a week.

- **Rosters in the client's zone.** A shift is written as *09:00 America/New_York, 540 minutes* — the hours as sold. The tool works out what that is in Manila on each date: 22:00–07:00 in January, 21:00–06:00 in July, because New York moved its clocks and Manila did not. Nobody re-types the roster.
- **Adherence, conformance and shrinkage, kept apart.** Adherence asks whether the agent was in seat *at the rostered times*. Conformance asks only whether the hours add up. A full shift worked two hours late is 100% conformance and 75% adherence. Shrinkage is the same gap in minutes, split into late, away, left early and never turned up.
- **A half-hour grid.** Rostered heads against in-seat heads per interval, aligned to the clock. An average over a shift hides the fact that everybody took lunch at once.
- **Coverage against what was sold.** Per client, in their zone, with short intervals and completely uncovered ones called out separately.
- **The minutes payroll needs.** Ordinary hours, hours past the eight-hour day, hours inside the 22:00–06:00 night window, and the overlap of the last two — from what was actually worked, plus an indicative peso figure at the rates you set.
- **An append-only attendance log.** Corrections add lines; they never replace them. Entries written down late are stamped and need a reason.

### A worked example

Mika is rostered 22:00–07:00 Manila on 15 January, with an unpaid hour off at 02:00. Eight paid hours. The clock records a login at 22:10, the break as rostered, and a logout at 07:00:

```
adherence     97.92%   470 of 480 rostered minutes in seat
shrinkage     10m      all of it late (the grace window is 5m)
payable       470m     logged in, less the unpaid break actually taken
night         410m     22:10–02:00 and 03:00–06:00
amount        ₱851.66  ₱783.33 ordinary + ₱68.33 night differential, at ₱800/day
```

Had Mika logged in at 22:00, worked straight through the break and logged out at 09:00:

```
Ordinary hours              480m  @ 100%  ₱800.00
Overtime                    180m  @ 125%  ₱375.00
Night shift differential    480m  @  10%   ₱80.00
                                          ₱1,255.00
```

The meal break nobody took is paid, because a meal period that is worked is working time — and the overtime it creates is a figure a spreadsheet roster almost never captures.

## Who it's for

Micro-BPOs, virtual-assistant shops and small outsourced support or back-office teams in the **Philippines** — the ten-to-fifty-seat operations where the ops lead also runs payroll, staffing a handful of clients across Manila, Sydney, London and the American time zones.

## The named rules it implements

Every statutory figure is a **minimum** and every one is an editable setting. Your own agreement may pay more and often does; it cannot pay less, and the tool refuses a figure below the floor rather than quietly calculating with it. All from the **Labor Code of the Philippines (Presidential Decree No. 442, as amended)** unless the row names another source.

| What the tool does with it | The rule |
| --- | --- |
| Hours past eight in a day are overtime, over all of the agent's shifts that day | **Article 83** — normal hours of work shall not exceed eight hours a day |
| The default unpaid meal break on a shift | **Article 85** — not less than sixty minutes time-off for the regular meal |
| Night minutes counted 22:00–06:00, paid at least 10% more | **Article 86** — a night shift differential of not less than ten per cent of the regular wage for each hour worked between ten o'clock in the evening and six o'clock in the morning |
| Overtime at least +25%, or +30% on a rest day or holiday | **Article 87** — work beyond eight hours plus at least twenty-five per cent; overtime on a rest day or holiday is that day's rate plus at least thirty per cent |
| Seven shifts in a row with no clear day raises a warning | **Article 91** — a rest period of not less than twenty-four consecutive hours after every six consecutive normal work days |
| Rest-day and special-day hours at least +30% | **Article 93** — work on a scheduled rest day or a special day, plus at least thirty per cent |
| A special day that is also the rest day at least +50%: 150% for the first eight hours, 150% x 130% = 195% past them | **Article 93(c)** and article 87 ([text of the Code](https://lawphil.net/statutes/presdecs/pd1974/pd_442_1974.html), read 22 December 2026); long-standing, no start date |
| Regular-holiday hours at least +100% | **Article 94** — work on a regular holiday is paid twice the regular rate |
| A regular holiday that is also the rest day at least +30% on top of the holiday rate: 200% x 130% = 260% for the first eight hours, 260% x 130% = 338% past them | DOLE's holiday pay rules ([advisory for 2025, as reported](https://newsinfo.inquirer.net/2018824/dole-releases-pay-rules-for-2025-holidays-special-days); [DOLE Bureau of Working Conditions slides](https://cda.gov.ph/wp-content/uploads/2019/07/coopsday-DOLE-BWC-FAQs-on-Labor-Standards.pdf)), read 22 December 2026; long-standing, no start date |

The grace windows, the adherence target and the reporting interval have **no statutory basis at all**; they are management practice and the settings say so. None of them ever reduces the minutes that feed pay.

## Install &amp; run

One binary, nothing outside the Go standard library. Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o shift-roster-adherence-micro-bpo .
./shift-roster-adherence-micro-bpo

# or run it straight from the source
go run .

# choose a different port or data file
./shift-roster-adherence-micro-bpo -addr 127.0.0.1:8137 -data ~/roster.json

# run the tests
go test ./...
```

Then open `http://127.0.0.1:8080/`. It binds to loopback, so it is not reachable from your network unless you deliberately change `-addr`.

Start under **Agents &amp; clients**: add your agents with their daily or hourly rate, then each client with the zone their hours are quoted in and the cover they bought. Then build the roster, or import the spreadsheet you already have.

### Importing your spreadsheet

A header row with `agent`, `date`, `start` and either `end` or `minutes`. An `end` earlier than the `start` is an overnight shift, not an error. Optional: `client`, `zone`, `break_minutes`, `break_after_minutes`, `rest_day`, `holiday`, `note`. Unknown columns are ignored and bad rows are reported by line number while the good ones are kept.

Everything comes back out as CSV: the roster, the adherence report, the half-hour grid, the payroll minutes and amounts, and the whole attendance log including every superseded line.

## Who can read the local data file

One JSON file at the path given by `-data`, printed at startup and shown in the interface. It holds your roster, your attendance log, and your agents with their wage rates.

- It is created with **owner-only permissions (`0600`)**: on your account, only you and processes running as you can read it.
- **Anyone with administrator or `root` access on the machine can still read it**, as can anyone with a copy of the disk or of your backups. The file is not encrypted. Put it where you would put a payslip, and if the machine is shared, give the tool a path inside your own home directory rather than a shared folder.
- It is written **atomically** — to a temporary file in the same directory, then renamed — so an interrupted write cannot corrupt what you already had. Back it up by copying that one file.
- Nothing else about a person is kept: no address, no government numbers, no bank details. This is a roster, not an HR system.

Nothing leaves your machine. The interface is embedded in the binary, the tool binds to loopback, and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no update check, no third-party script or font, and no connection to any payroll or workforce service.

## Attendance is an employment record

The log is **append-only**: nothing in it is ever edited and nothing is ever deleted.

- A wrong entry is corrected by appending another that supersedes it, **with a reason**. Both lines stay in the record and in the export for ever.
- Two times are kept and they are different questions: when the thing happened, and when somebody wrote it down. The gap is measured, stamped on the entry and shown. Past the grace window an entry is accepted **only with a reason** — it is not refused, because the honest late entries are common and refusing them is how a shop ends up keeping the real record somewhere else.
- The log only moves forward, and nothing is recorded as having happened in the future.
- An attendance import **appends**. There is no replace mode and there will not be one.

## Scope and accuracy — what it does NOT do

- **It is not payroll.** Minute counts and an indicative amount at the rates you enter. No payslips, no 13th-month pay, no SSS, PhilHealth, Pag-IBIG or withholding tax, no payroll periods.
- **It ships no holiday calendar.** Regular holidays and special non-working days are proclaimed yearly; a stale list would be worse than none. Each shift carries a flag you set.
- **It does not know your wage order** or your region's minimum wage, and will not check a rate against one.
- **It does not ask your headcount.** Holiday pay under article 94 does not reach retail and service establishments that regularly employ fewer than ten workers. The tool prices every shift flagged as a regular holiday at the holiday rate, whoever the employer is. In the same way, retail and service establishments that regularly employ five workers or fewer do not owe the night differential ([note](https://laborlaw.ph/night-shift-differential/), read 22 December 2026), and the tool adds it all the same.
- **The kind of day covers the whole shift.** A night that runs into or out of a holiday or a rest day has to be entered as two shifts that meet at midnight, each marked for its own day. One login is divided between them, and overtime still counts past eight hours in all.
- **Work nobody rostered** is added to the agent's nearest shift within a day, and left out of every report when there is none.
- **It prices hours worked.** The day's wage owed for a regular holiday nobody worked is not in its figures.
- **It does not watch anybody.** No screenshots, no keystroke counting, no activity monitoring. It records clock-ins somebody entered, and nothing else.
- **It does not forecast.** No Erlang calculation, no volume model, no shift optimiser.
- **A monthly salary needs a divisor** that varies by employer, so enter your own daily equivalent rather than have the tool guess one.
- **The figures are only as good as the clockings.** A shift nobody logged into reads as an absence whether or not it was worked, and the tool says so rather than filling the gap in.

This is a tool, not legal advice. Check the current DOLE handbook and your own arrangement before any figure here reaches a payslip.

## If you used this tool before 22 December 2026

**Its totals were too high for anybody who worked on consecutive days.** An agent's clockings were counted for every shift up to a day either side, so four eight-hour nights came to 56 hours instead of 32, and a missed shift between two worked ones was not shown as an absence. A night on the last day of a period was also paid again in the next one. Your roster and log are unchanged and are now counted once, so amounts and adherence come out different from what you exported before: compare them with what you paid. Hours for two clients on one day now add up towards the same eight.

It priced a special day on the rest day at the higher of the two single-day premiums (130%) and a regular holiday on the rest day at the holiday rate alone (200%). Both were below the minimum. Your roster, log and settings open unchanged and those shifts still come to the same amount until you press **Use these rates**. Until then every screen says so, the payroll view counts the shifts affected, and the payroll CSV marks them in a new last column, `rest_day_rate_missing`. Amounts are worked out afresh each time, so after you press it earlier shifts come out higher too: compare them with what you paid.

## How it is built

```
main.go                  flags, the embedded interface, the loopback listener
server.go                stdlib net/http JSON API, same-origin only
store.go                 one local JSON file, atomic owner-only writes
internal/roster/         every piece of logic worth testing, no HTTP and no files
  clock.go               Date, Clock and Minute — the timezone-safe instant
  zone.go                IANA zones, and what to do about an hour that was skipped
  interval.go            the interval-set algebra every minute count is built from
  shift.go               a shift as a start and a length; breaks as elapsed minutes
  attendance.go          the append-only log and the sessions it produces
  adherence.go           adherence, conformance, shrinkage and the half-hour grid
  pay.go                 centavos, the night window, the overtime split
  register.go            the whole register: agents, clients, roster, coverage, rest
  csv.go                 spreadsheet in, spreadsheet out
web/                     the local interface, embedded in the binary
docs/                    the explainer site
```

Standard library only. `go test ./...` covers the overnight arithmetic, the clock changes, the interval algebra, the append-only rules and the pay split; `gofmt -l .` is empty and `go vet ./...` is clean.

## Part of Open MSME

Free, open-source tools for micro and small businesses in India and the Philippines: <https://sreenivas-sadhu-prabhakara.github.io/openmsme/>

MIT licensed — see [LICENSE](LICENSE).
