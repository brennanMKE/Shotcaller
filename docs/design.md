# Shotcaller: a minimal UI

Built as planned, with these changes: until setup is done, the main window shows only the guide, with three steps (agent, speech servers, microphone) and without the controls that can't work yet, and the guide returns when there is no agent; the dock also says whether the speech servers answer (#0038); a request is sent a quarter second after its words, or with the button (#0039), so there is no **Send after a pause of**; saved servers are looked at every minute, and the network also at the start once a person has asked for it; the colors are paler, and a person can choose among five themes, light or dark (#0040, section 2); on a Mac the guide can install the speech servers itself, with progress and the time left (#0041, section 5).

Design plan, 2026-12-24.

![Ten screens of the app in light colors](images/design-light.png)

![Ten screens of the app in dark colors](images/design-dark.png)

Both pictures show the app as it is, with example content. Top: not listening, listening, hearing, working, speaking. Bottom: needs permission, a turn that failed, setup on this Mac, and Settings with the speech servers and the colors.

## 1. Principles

1. **One glance.** A round mark and two words say what the app does now: it listens, hears you, works, speaks, or needs you. They are always in the same place.
2. **One main control.** The big button turns the microphone on and off, or is held to talk. Stop is beside it, only while there is something to stop.
3. **What needs a person is never hidden.** It sits between the conversation and the controls, in every state, and other views show a button that leads to it.
4. **Orange means "now".** Orange is used for something live (hearing, working, Stop) or waiting for you. Never for decoration, and never as the only sign: words and a shape say the same.
5. **Settings are for people, the developer window is for numbers.** Times, levels, versions, raw records and logs leave the main window.
6. **The view changes, the engine does not.** `conversation.mjs`, `talk.mjs`, `speaker.mjs`, `routing.mjs` stay as they are. Section 9 lists the few additions on the Go side, and why.

## 2. Colors

Changed by #0040. The first plan took the banner's cream as the window's color, and that made the window, its cards and its fields almost one color. Now the window is a paler paper, and cards, fields, buttons and answers are close to white on it, so each can be told from the others. What the person said is a pale green. The green of the headset is the main button and the state mark, and orange is still the arrow's orange.

There are five themes. Each is one set of colors in `frontend/style.css`, with a light and a dark value (`light-dark()`). A person chooses one in Settings, under **Colors**, and whether it is light, dark or as the system has it.

| Theme | Window, card (light) | Main button (light) | Window, card (dark) | Main button (dark) | What it is |
|---|---|---|---|---|---|
| `green` Green, the default | `#f1e8d6`, `#fffdf8` | `#3a5a33` | `#141a13`, `#252e23` | `#a8c38a` | The app's icon: green on cream |
| `gray` Gray | `#f1f1ef`, `#ffffff` | `#2c2e32` | `#161718`, `#27282b` | `#e4e4e6` | No color but the orange |
| `blue` Blue | `#e8eef6`, `#fbfdff` | `#1f4f8f` | `#0f1622`, `#1d2736` | `#8fbcf5` | Cool |
| `plum` Plum | `#f6ecf0`, `#fffbfc` | `#6a2452` | `#1c1219`, `#2e202a` | `#e3a6c9` | Warm |
| `contrast` Contrast | `#f0f0f0`, `#ffffff` | `#000000` | `#000000`, `#1b1b1b` | `#ffffff` | Black and white, black or white borders, text at 7:1 or more |

The accent is orange in every theme (`#f99212` light, `#fca42a` dark; a yellower `#ffa200` and `#ffc400` in Contrast), because it has one meaning everywhere: live now, or needs the person.

**How a theme is chosen.** `config.json` has `theme` (one of the names above) and `appearance` (`system`, `light` or `dark`). A file without them gets `green` and `system`; a value that this version doesn't know gets the default too, and the page says that the file has a mistake, as for every other option. Go puts both into the page before it is sent (`<html data-theme="…" data-mode="…">`, in `theme.go`), so a window never shows other colors first. In the page, `paint()` in `ui.js` sets the same two attributes when a choice is made, before it is saved; if saving fails, the saved colors come back. The main window sends the event `colors` so that the developer window follows. `[data-theme]` selects a set of colors and `[data-mode]` sets `color-scheme`. A sample in Settings is an element with its own `data-theme`, so it shows that theme's colors without any color being written twice.

**In Settings.** `#themes` is a group of radio buttons (`role="radiogroup"`, named "Theme"): each has a sample of three colors (card, main button, accent on the window's color) and the theme's name in words. The chosen one has the radio button's dot, a darker border and bold text, so the choice is not shown by color alone. `#appearance` is a select: "The system's choice", "Light", "Dark".

The colors of the default:

| Token | Light | Dark | Used for |
|---|---|---|---|
| `--bg` | `#f1e8d6` | `#141a13` | Window |
| `--surface` | `#fffdf8` | `#252e23` | Dock, cards, fields, buttons, answers |
| `--you` | `#d5e1be` | `#36472f` | What the person said; chosen tab |
| `--ink` | `#222c1f` | `#f3ead8` | Text |
| `--muted` | `#525b49` | `#b4bba4` | Hints, second lines |
| `--line` | `#ddd1b8` | `#353f32` | Dividers. Decoration only |
| `--edge` | `#757e6a` | `#7e8a70` | Borders of buttons and fields |
| `--accent` | `#f99212` | `#fca42a` | Live now, or needs you |
| `--on-accent` | `#222c1f` | `#141a13` | Text on orange |
| `--primary` / `--on-primary` | `#3a5a33` / `#fffaee` | `#a8c38a` / `#141b12` | Main button |
| `--bad` | `#a3301d` | `#ffa590` | Errors |
| `--good` | `#2f6b2a` | `#b0d38c` | "Works", done steps |
| `--mark` | `#33442e` | `#36472f` | The round state mark, like the app icon |
| mark glyphs | `#f9e5c8`, `#b4b284`, `#f99212` | same, orange `#fca42a` | Glyph in the mark |

The mark keeps the images' own colors: dark green `#33442e`, cream `#f9e5c8`, light sage `#b4b284`. Brass `#ac8e5d` is not used.

### Contrast (WCAG 2.1; text needs 4.5, borders and glyphs 3.0)

Of the default, and the lowest value among all five themes:

| Pair | Light | Dark | Lowest of any theme |
|---|---|---|---|
| `--ink` on `--bg` | 11.91 | 14.80 | 11.91 |
| `--ink` on `--surface` | 14.27 | 11.76 | 11.76 |
| `--ink` on `--you` | 10.60 | 8.37 | 8.37 |
| `--muted` on `--bg` | 5.85 | 8.92 | 5.85 |
| `--muted` on `--surface` | 7.00 | 7.09 | 6.47 |
| `--muted` on `--you` | 5.20 | 5.04 | 4.85 |
| `--on-primary` on `--primary` (main button) | 7.49 | 9.07 | 7.49 |
| `--on-accent` on `--accent` (Stop, "Needs you" mark, warning chip) | 6.32 | 8.83 | 6.32 |
| `--bad` on `--bg` / `--surface` | 5.76 / 6.89 | 9.30 / 7.39 | 5.76 |
| `--good` on `--bg` / `--surface` | 5.30 / 6.34 | 10.57 / 8.40 | 5.30 |
| `--edge` on `--bg` / `--surface` (borders) | 3.49 / 4.17 | 4.85 / 3.85 | 3.49 |
| `--primary` on `--bg` / `--surface` (the main button's shape) | 6.41 / 7.68 | 9.13 / 7.26 | 6.41 |
| Mark glyphs on `--mark`: cream, light sage, orange | 8.50, 4.80, 4.56 | 8.13, 4.59, 4.99 | 4.56 |
| `--surface` on `--bg` (a card on the window; no limit) | 1.20 | 1.26 | 1.13 |
| `--accent` on `--bg` | 1.89, too low | 8.83 | |

Because orange on the window's color is below 2 in light mode, an orange shape never stands alone there: an orange button or chip has a 1 px `--ink` border and dark text, and the orange glyph sits inside the dark mark. Disabled controls use `opacity: .5` (WCAG excludes them). `frontend/style.test.mjs` reads every theme from `style.css` and fails if a pair of this table is below its limit in light or dark; for Contrast the limits are 7 and 4.5. It also fails if a color is written outside the themes, if a theme lacks a color, or if `style.css`, `index.html` and `internal/config` don't know the same themes.

### Type and shape

- `font: 15px/1.5 system-ui, sans-serif`. Section titles (`h2`) and the guide's title use `ui-serif, "Iowan Old Style", Georgia, serif`, like the banner. Code uses `ui-monospace, Menlo, Consolas, monospace`. No web fonts, no network assets. Icons are inline SVG.
- Bubbles and cards: 10 px radius. Buttons: 8 px, 32 px high. Main control and Stop: 46 px high, fully round.
- Korean: `word-break: keep-all; overflow-wrap: anywhere` in bubbles, so lines break between words.

## 3. Main window (Talk)

Window: 440 × 700 at first start, `MinWidth: 360`, `MinHeight: 480` (`main.go`; today 640 × 760 and no minimum). The body is a column that fills the window: bar, conversation (scrolls), attention (fixed), dock (fixed). The page itself never scrolls in Talk.

```
┌────────────────────────────────────┐
│ [Elliot on This comput… ▾] [New] ◷ ≡ │  bar
│ (notice line, only when it says something)
│                                    │
│            conversation            │  #log, scrolls, newest at the bottom
│                                    │
│ ┌ cards that need you ───────────┐ │  #attention, never scrolls away
│ └────────────────────────────────┘ │
│ (●) Listening          [Send now]  │  dock: mark, #state, #status
│     The microphone is on.          │
│ [      Stop listening     ] [■ Stop agent]
│ [ Or type a request        ] [Send]│
└────────────────────────────────────┘
```

### Bar

- `#agent`: the select, as today, with the same option texts. It takes the free width and cuts long text with "…".
- `#new`: text "New", `aria-label="New conversation"`.
- History and Settings: icon buttons (clock, sliders) with `aria-label` and `title`. They keep `data-view="history"` and `data-view="settings"`.
- In History and Settings the bar shows `‹ Talk` (`data-view="talk"`) in place of the agent and New. The chosen view has `aria-current="page"`.
- `#needs` (new, hidden by default): in History and Settings, when something needs a person, an orange button "Needs you" leads back to Talk.
- `#agents` (the notice line, as today): "No agent is set up. Add one in Settings.", "Starting the runner…", or the runner's problem. Empty means no line.
- The `<h1>` stays in the page for screen readers, but is not shown (`.sr-only`): the window title says the name.

### Conversation

`#log` as today: request right on `--you`, answer left on `--surface`, `#partial` as a dashed bubble at the end. Changes:

- `.times` under an answer shows only the agent and computer ("Mina on Attic"), and only when there are several agents. The durations move to the developer window.
- The log is a region that can be scrolled with the keyboard (`tabindex="0"`, `aria-label="Conversation"`).
- `#guide` (first run) is the first thing in this scrolling area.

### Dock

**The mark** (`#orb`, new, `aria-hidden="true"`): a 44 px circle with one glyph. The glyphs follow the picture in the banner: a sound wave, the chevron, the speech bubble.

**`#state`** (new, `role="status"`): one or two words, 17 px, bold. **`#status`** (stays): one line of detail, cut with "…" (the full text in `title`). Both have a fixed height, so the dock never changes its height while steps arrive.

| When (first that fits) | Mark | `#state` | `#status` |
|---|---|---|---|
| A problem (`problem` or `talk.problem`), and no piece is unheard | flat line | Something is wrong | the message, in `--bad`. `#fix` "Open settings" is shown |
| `talk.hearing` | tall wave, orange, pulses | Hearing you | empty; "Go on, or wait…" while pausing |
| Transcribing | tall wave, orange | Transcribing | empty |
| Something needs you (see 4) | "!" on orange | Needs you | the first that fits: "⟨agent⟩ waits for your permission." · "Which agent do you mean?" · "Did you say that, or did the app?" · "Try again, or say more." |
| Speaking | speech bubble | Speaking | In a computer-generated voice. |
| Working | chevron, orange, moves a little | Working | the step, or empty |
| Checking (from the developer window) | flat line | Checking | You will hear two short sets of tones. |
| Microphone waits | flat line | Starting | Waiting for the microphone… |
| Microphone on | low wave, cream | Listening | The microphone is on. |
| Guide open, nothing above fits | flat line | Not set up yet | Step ⟨n⟩ of 4 |
| An earlier request has ended | "!" on orange | Needs you | An earlier request has ended. |
| Otherwise | flat line | Not listening | empty. With "hold a button": "Hold the button or the space bar." |

`talk.phase` is unchanged; this table is view code in `main.js` (`draw()`), with a small pure function `shown(state)` in a new `frontend/view.mjs` so that Node can test the order.

**Small buttons at the right of the state line**, as today: `#done` "Send now" and `#discard` "Discard" while hearing; `#again` "Say it again" after speech was stopped; `#fix` "Open settings" with a problem.

**Controls row:**

- `#listen`, the main control, takes the free width. Texts as today: "Start listening" / "Stop listening", "Hold to talk" / "Talk now" / "Wait…". It is the dark primary button while the microphone is off, and an outlined button while it is on, so "on" is not shown by color alone (`aria-pressed` stays).
- `#quiet` "Stop speaking" and `#stop` "Stop agent": orange, with a square. Each is in the page always and shown only while it can be used: `#quiet:disabled, #stop:disabled { display: none }`. `main.js` keeps setting `disabled`, so nothing in the engine or the tests of it changes. Both can show at once; they stay two actions.
- Row under it: `#compose` with `#text` ("Or type a request") and `#send`.

At 360 px the controls row holds "Stop listening" and "Stop agent" side by side (see mock 4 and 5). If both Stop buttons show, the row wraps and the two Stop buttons share the second line.

### Keys

- Tab order: bar, conversation, attention, dock. At the start the focus is on `#listen`.
- Space: hold to talk, as today. Escape: stop speaking (new; it does not stop the agent, which costs work). Command or Control with `,`: Settings. With `N`: new conversation. With Shift and `D`: the developer window.
- Focus ring: 2 px, 2 px away; `--ink` in light and `--accent` in dark.

### Screen readers and motion

- `#state` and `#status` are both `role="status"`. `#state` changes only with the state, so a state is said once.
- The mark is hidden from screen readers. Animations (the pulse while hearing, the chevron's move) run only with `prefers-reduced-motion: no-preference`. Shape and words say the same without them.
- The sound level is not animated in the main window (the pulse has a fixed rhythm). The real level is in the developer window.

## 4. Things that need a person

A new container `#attention` between `#log` and the dock holds, in this order: `#approvals`, `#choice`, `#doubted`, `#unheard` (new card), `#waiting`. It is `flex: none`, at most 62 % of the window's height, and scrolls inside itself; the conversation gets the rest. It is hidden when all of its parts are hidden. Each card has a 1 px `--edge` border; cards that ask a question have a 5 px orange left border.

- **`#approvals`** "Waiting for your permission": unchanged in words and behavior. Per site: "⟨agent⟩ on ⟨computer⟩ wants to connect to **⟨host⟩**." with "Refuse" and "Allow for this request" (primary). The hint stays: "A site can receive anything the agent can read in its folder. Without a click, the answer is no after 2 minutes." Only a click decides (`approvals.js` stays). `steady("approvals-list")` stays: a click within 700 ms after the list moved does nothing. Because the dock's height is fixed and the attention area is fixed to the bottom, the list moves only when a card above it appears or goes.
- **`#choice`**: "Which one do you mean?" and one button per agent. Unchanged.
- **`#doubted`**: "Heard “…”, which the app had just said itself." and "Send it". Unchanged.
- **`#unheard`** (new card around existing buttons): shown while `talk.unheard`. Title "Part of what you said was not heard". Then the reason in `--bad` (`#unheard-text`, from `talk.problem`), and the buttons `#retry` "Try again" (primary), `#discard-unheard` "Discard" (the handler of `#discard`, which stays on the state line for hearing) and "Open settings" (`data-open="servers"`). The state then says "Needs you", not "Something is wrong". "Send now" (`#done`) stays on the state line, because it belongs to hearing.
- **`#waiting`** "Earlier requests": unchanged in words and behavior, with "Stop" or "Dismiss" and `steady("waiting-list")`.

**Needs you** is true when: there is an approval; or `talk.choice`; or `talk.doubted`; or `talk.unheard`; or an earlier request has ended (`answered`, `failed`, `unknown`, `not_started`). Then:

- The mark and `#state` say so (table above), unless the person is speaking. An earlier request that has ended is less urgent, so it never hides that the app listens, works or speaks.
- `#needs` shows in the bar of History and Settings.
- The tray says so: `PageState` gets `needs bool`; `trayStatus` returns "Needs you, microphone on/off"; the tray icon gets a small filled dot at the top right. The window is not shown by itself: the spoken notice and the notification do that job today, and stay.

## 5. First run

**As built (#0041).** The guide has three steps: voice, agent, microphone. On a Mac that can run the servers, the voice step offers **Set up on this Mac** and says the size of the download before anything starts. While it runs, it shows a bar, how much is downloaded and about how long it still takes, and the next step is already open. It can be stopped, and goes on where it was. **Use another Mac that has them** leads to the search. The same card is in Settings under **On this Mac**, where the servers can also be removed. The rest of this section is the first plan.

`#guide` shows while `setup_done` is false, as today, at the top of the conversation. The same four steps and ids. Step 1 changes: it starts a search.

Title: "Set up Shotcaller". Each step has a number in a circle, a title, and, only for the current step, a hint and buttons. A done step shows "✓" and its sentence.

| Step | Not done | Buttons | Done |
|---|---|---|---|
| `#step-servers` | **Find the speech servers.** "Earshot hears you and Mouthpiece speaks. They run on a Mac of yours." Under the buttons: "Your computer may ask whether Shotcaller may find devices on your local network. Allow it." | `#guide-find` "Look on this network" (primary) · "Type an address" (`data-open="servers"`, as today) | ✓ Both speech servers work. |
| `#step-microphone` | **Allow the microphone.** | `#allow` "Allow the microphone" | ✓ The microphone works. |
| `#step-agent` | **Add an agent.** "And the folder it works in." | "Add an agent" (`data-open="agents-section"`) | ✓ ⟨name⟩ is ready. |
| `#step-hello` | **Ask the agent to say hello.** | `#hello` "Say hello" | ✓ The agent has answered. |

`#setup-done`: "Close this guide", or "Done" when all four are done.

`#guide-find` opens Settings at Speech servers and starts the search there (section 6). The person sees the found servers after two seconds, selects "Use" on one Earshot and one Mouthpiece, and enters a token if one is asked for. While the guide is open, Settings shows a bar at its bottom, `#guide-back`: "Step ⟨n⟩ of 4 is done." with the button "Go on", which returns to Talk.

Until an agent is ready, `#listen` and `#send` are disabled, and the state says "Not set up yet".

## 6. Settings

One page that scrolls, as today, so every id stays reachable. At the top a row of links, `#settings-index`, jumps to the sections. Order (most needed first):

1. **Speech servers** (`#servers`), new list, below.
2. **Agents on this computer** (`#agents-section`): unchanged.
3. **Listening and voice**: `#mode`, `#microphone`, `#language`, `#voice`, `#pause`, `#progress`, with today's labels and hint.
4. **Shortcut and notifications**: `#shortcut` with `#shortcut-name`, `#notify`, with today's hint.
5. **Other computers** (`#runners-section`): unchanged.
6. **Colors** (#0040): `#themes` and `#appearance`, see section 2.
7. **History**: unchanged.
8. **About** (new): `#version`, and `#developer` "Open the developer window", with the hint "For checks, times and logs. It never shows what was said."

"Check this computer" (`#check`, `#checking`, `#results`) leaves this page for the developer window. `#settings-status` stays at the top and is scrolled to on an error, as today.

### The server list

One list per kind, in one place. A row is a saved address, a found server, or both (the same address, compared after cleaning: lower-case host, default port, no slash at the end).

```
Speech servers                    [Look again]  Found 3 servers. Use only a computer that you know.

Earshot  hears you
  Studio Mac  ✓ Works                                   [Remove]
  http://studio.local:8090 · version 1.2 · in use · not encrypted
  attic.example.ts.net  ✕ Not reachable                 [Remove]
  https://attic.example.ts.net/earshot · Is Tailscale connected on this computer?
  Den  ○ Found  ! Can't transcribe now                  [Use]
  http://den.local:8090 · version 1.1 · needs a token · not encrypted
  A token is in the keychain.  [Change] [Remove token]
  [ http://127.0.0.1:8090            ] [Add]

Mouthpiece  speaks
  …
[x] Look on this network when I open Settings
```

**The states.** Go works them out (section 9) and the page only shows them. Each has a sign and words, never color alone.

| Code | Shown as | Means |
|---|---|---|
| `works` | ✓ Works (green) | `/healthz` answered, and the server took the token, or needs none |
| `unreachable` | ✕ Not reachable (red) | No answer from `/healthz`. For a `.ts.net` address the second line adds "Is Tailscale connected on this computer?" |
| `needs_token` | ! Needs a token (orange) | It answered, wants a token, and none is saved |
| `token_refused` | ✕ Token refused (red) | It answered and refused the saved token |
| `unable` | ! Can't transcribe now / ! Can't speak now (orange) | It answered, and says it can't do its work now |
| `other` | ✕ Another kind of server (red) | Something else answered there, or the two addresses are swapped |
| `found` | ○ Found (muted) | Announced on this network and not saved. With "· reachable" on the second line if `/healthz` answered |
| (none yet) | Checking… | The first check has not come back |

Second line: the address, then what applies of "version ⟨x⟩", "in use" (the first saved address that works; requests go there), "needs a token", "not encrypted" (`http` that is not a `.ts.net` name, as today), "also found on this network".

**Actions.**

- **Use** (found row). If a token is saved for that kind, or the address is not encrypted, ask first with the `#confirm` dialog: "Use ⟨name⟩ at ⟨address⟩ as Earshot? It will get your Earshot token. Use only a computer that you know." plus, if it applies, "The connection is not encrypted, so others on this network could read the token and what you say." Buttons "Use it" and "Cancel". Then the address is saved as the first one and the list is checked again. Nothing is ever saved or sent a token without that click.
- **Remove** (saved row): removes the address, after the usual warning if requests are running.
- **Add**: `#earshot-address` and `#earshot-add`. A typed address is saved as the first one. Typed addresses are how Tailscale servers are added: mDNS does not cross Tailscale.
- **Token**, one per kind as today: `#earshot-saved` says "A token is in the keychain.", "The token is in ⟨file⟩" or "No token is saved." Then `#earshot-token` (password field), "Save", "Use a file…", and `#earshot-remove` "Remove token". When a row says "Needs a token", the field is shown open with the focus hint "Enter the token of ⟨name⟩."
- `#earshot-status` stays as the line for errors of that kind. `#token-hint` stays.

**Searching.**

- `#find`: "Look on this network", and "Look again" after the first search. One button searches for both kinds at once.
- Before the first search, under the button: "The first time, your computer may ask whether Shotcaller may find devices on your local network. Allow it."
- While it searches: the button is disabled and `#find-status` says "Looking… This takes 2 seconds."
- After: "Found ⟨n⟩ servers. Use only a computer that you know." Or: "Nothing was found on this network. If your computer asked whether Shotcaller may use the local network, allow it and look again. Servers on Tailscale are not found this way: type their address."
- **When a search starts.** Never before a person asked once. The first search is always a click (`#find` or `#guide-find`), so a system prompt follows a click and the page has said that it may come. That click sets the new setting `discovery` to true. While it is true, a search also starts each time Settings opens, and when the person selects "Look now" in the developer window. `#discovery` "Look on this network when I open Settings" turns it off. There is no search at app start and none in the background.
- **Checks without a search.** Saved addresses are checked when Settings opens, after every change, every 30 seconds while the Speech servers section is on screen, and once after a turn failed with a network error. That is `/healthz` plus the present `/v1/info`, to saved addresses only.
- **Why it stays useful after setup:** saved rows get the computer's name and "can't … now" from the announcement; a new or moved server appears as a found row next to a saved row that says "Not reachable"; and the developer window shows the raw records.

**Rules that hold, and where:**

- Found data is untrusted text. It is shown with `textContent`, names are cut at 64 characters, and `internal/discover` already drops what can't be printed. A found address is refused if a typed one would be.
- A token goes only to saved addresses. A found row gets `GET /healthz` without a token, and nothing else.
- A person chooses: "Use" plus the question above.

## 7. Developer window

A second native window, made when first asked for and closed like any window. Opened by: Settings → About → `#developer`; the tray menu item "Developer window"; Command or Control with Shift and `D`. It is a new page, `frontend/developer.html` with `developer.js`, and uses the same `style.css`, and the same theme.

**Wails v3.2.0, checked in the module source:**

- `app.Window.NewWithOptions(WebviewWindowOptions{Name: "developer", URL: "/developer.html", …})` makes a window at any time (`pkg/application/window_manager.go`). `app.Window.GetByName("developer")` finds it again, so a second request shows and focuses the same one.
- `app.Event.Emit(name, data)` reaches Go listeners and every window (`EventProcessor.Emit` in `pkg/application/events.go` sends to all front ends). `Events.Emit` in a page goes through Go (`@wailsio/runtime/src/events.ts`), so it reaches the other window too.
- `window.RegisterHook(events.Common.WindowClosing, …)`, as `desktop.go` uses now, tells Go when the window closes.
- Options: 560 × 680, `MinWidth: 360`, microphone and camera denied. It needs no microphone: the main window measures.

**How data gets there.** The main window is the only one that hears and speaks. While a developer window is open, it sends small events named `dev`. Go tells it with the event `developer` (`{open: true|false}`) and the call `DeveloperOpen()`. Events from Go (`agents`, `listener`, `pairing`, `waiting`, `approvals`, `accept`) already reach every window, so `developer.js` listens to them itself.

**What it shows** (one page that scrolls; mock 10):

1. **Now**: state, microphone, listening mode; the sound level as a bar and a number in dB, ten times a second; versions of Shotcaller, each runner, Earshot and Mouthpiece (from `/healthz`).
2. **Check**: `#check` "Run check", `#checking`, `#results`, with today's texts. The click sends `dev-check`; the main window runs today's `runCheck()` and sends each result back. The `--check` flag works as today, in the main window.
3. **Times of the last requests**: a table of the last 20, by a short id: heard, text, answer, sound (today's `run.times`).
4. **Found on this network**: `#dev-find` "Look now", and each raw record: service, instance name, host and port, every TXT pair.
5. **Connections**: runners (name, system, build, connected, problem) and the listener's state.
6. **Events**: a log of turn detection (hearing on and off, pauses, a turn's end with its length in characters), speech servers (kind, seconds of sound, time taken, error code), agents (asked, accepted, answered, stopped, with the short id), connections. Buttons: "Pause", "Clear", "Copy log".

**Privacy.**

- No request, transcript, answer, step text or sound ever goes into a `dev` event. A step often has a path or a command, so only "a step arrived" is logged. One function builds every event, `devEvent(kind, fields)` in a new `frontend/debug.mjs`. It keeps only keys from a fixed list, and only numbers, booleans and strings of at most 80 characters from fixed sets (codes, states, ids, agent and computer names). A Node test feeds it text and expects it to be dropped.
- The log lives in the developer window's memory, at most 500 lines, and is gone when the window closes. Nothing is written to disk, to `localStorage` or to the terminal. "Copy log" is the only way out, and a person does it.
- The main window sends `dev` events only while the developer window is open.
- The header of the Events part says: "Kept in memory, gone when this window closes. It never shows what was said."

## 8. What moves, and what is removed

| Today | After |
|---|---|
| Header with "Shotcaller" and three text tabs | Bar with agent, New, and two icon buttons; `‹ Talk` in other views |
| Row of Start listening, Stop speaking, Say it again, Stop agent | Dock: `#listen` and, only when usable, `#quiet` and `#stop`; `#again` on the state line |
| Agent and New conversation in their own row | In the bar |
| `#status` with a red dot | Mark, `#state` and `#status` in the dock |
| Approvals, earlier requests, choice, doubted in the page's flow | `#attention`, fixed above the dock |
| Times under each answer | Developer window. The agent's name stays under the answer |
| Settings: "Check this computer" | Developer window |
| Settings: two forms with an address box, each with "Find on this network", "Test" | One list per kind with states; one "Look on this network"; "Test" is gone, because every row is tested by itself |
| Settings: `#version` at the end | Settings → About, with the developer window's button |
| Window 640 × 760, any size | 440 × 700, at least 360 × 480 |

Removed: the "Test" buttons; the red dot of `#status[data-live]`; the two "Find on this network" buttons.

### Ids

**Stay, with the same meaning** (the page test uses them): `listen`, `quiet`, `again`, `stop`, `agent`, `new`, `agents`, `status`, `done`, `retry`, `discard`, `fix`, `doubted`, `doubted-text`, `send-doubted`, `choice`, `choices`, `approvals`, `approvals-list`, `approvals-status`, `waiting`, `waiting-list`, `log`, `partial`, `compose`, `text`, `send`, `guide`, `steps`, `step-servers`, `step-microphone`, `step-agent`, `step-hello`, `allow`, `hello`, `setup-done`, `talk`, `history`, `settings`, `search`, `history-status`, `conversations`, `more`, `settings-status`, `mode`, `microphone`, `language`, `voice`, `pause`, `progress`, `notify`, `shortcut`, `shortcut-name`, `servers`, `token-hint`, `earshot`, `mouthpiece`, `earshot-token`, `earshot-saved`, `earshot-status`, `earshot-remove` (and the same for `mouthpiece`), `agents-section`, `local-agents`, `add-agent`, `agent-form` and its fields, `agents-status`, `agent-status`, `runners-section`, `runners`, `runners-status`, `listener`, `listener-port`, `listener-status`, `pair`, `pairing`, `pairing-code`, `pairing-status`, `pairing-copy`, `pairing-cancel`, `history-on`, `history-days`, `delete-history`, `version`, `confirm`, `confirm-text`, `confirm-yes`, `confirm-no`, and `nav [data-view]`, `[data-open]`.

**Go from the main page:** `earshot-urls`, `mouthpiece-urls`, `earshot-find`, `mouthpiece-find`, `earshot-found`, `mouthpiece-found`; `check`, `checking`, `results` (these three live in `developer.html` with the same ids).

**New:** `orb`, `state`, `attention`, `unheard`, `unheard-text`, `discard-unheard`, `needs`, `guide-find`, `guide-back`, `settings-index`, `find`, `find-status`, `discovery`, `earshot-list`, `mouthpiece-list`, `earshot-address`, `mouthpiece-address`, `earshot-add`, `mouthpiece-add`, `developer`. In `developer.html`: `dev-now`, `dev-level`, `check`, `checking`, `results`, `dev-times`, `dev-find`, `dev-records`, `dev-connections`, `dev-log`, `dev-pause`, `dev-clear`, `dev-copy`.

**Changes in `scripts/ui/user.js`:**

- Phase words: read `#state` ("Working", "Listening", "Hearing you") where the test reads `#status` now. `#status` keeps the step ("Reading main.go"), "Go on, or wait…", problems, and is "The microphone is on." while listening.
- "settings": save a server with `earshot-address` and `earshot-token` and `$("earshot").requestSubmit()`. "Token sent once" still holds.
- "servers on the network": one `#find`; rows in `#earshot-list`; "Use" asks with `#confirm` when a token is saved; nothing is saved before the click. The fake `FindServers` is replaced by a fake `Servers`.
- New tests: `#stop` and `#quiet` can't be clicked while disabled (already true through `visible()`); `#attention` is visible with an approval while the log has 30 rows; `#needs` shows in Settings; Escape stops speaking.
- `scripts/ui/overlay.mjs` replaces exact lines of `main.js` and `microphone.js`. Keep those lines, or change both together.

## 9. Additions outside the view, and why

1. **`Servers(search bool)` in Go** (`settings.go`, with a new `internal/speech` probe). The states need facts that only Go has: the token, the address rules, and `/healthz`. It returns, per kind, rows of `{name, url, saved, found, state, version, encrypted, needsToken, inUse}`. It checks `GET <base>/healthz` (no token, 2 s limit, no redirects, at most 64 bytes read, must match `ok <version>`) for every row at once, then `/v1/info` with the token for saved rows that answered. With `search`, it first runs `discover.Finder` for both kinds at once, so the whole call takes about two seconds.
2. **`discovery` in `config.Options`**, default false.
3. **`PageState.Needs`** and the tray's text and dot.
4. **`OpenDeveloper()`, `DeveloperOpen()`, the `developer` event**, and `discover` keeping the raw records of its last search for `FoundRecords()`.
5. **Window size and minimum** in `main.go`.

Nothing changes in `conversation.mjs`, `talk.mjs`, `speaker.mjs`, `routing.mjs`, the hub, the runner or the protocol.

## 10. Risks

- **The macOS Local Network prompt.** Its words and timing are not known yet (#0029 still has that check open). A new ad hoc build may be asked again; then a search on opening Settings shows a prompt that no click asked for. If that is seen, make `discovery` start false after each update, or remove the automatic search. Any request to a server on the local network can cause the same prompt, also today.
- **Probing found servers.** `GET /healthz` goes to an address that anyone on the network can announce. It carries no token, obeys the address rules, follows no redirect and reads 64 bytes. If that is still too much, show found rows as "Found" without "reachable" until "Use".
- **Clicks that do nothing.** If the attention area moves often, `steady()` refuses clicks often. The dock's fixed height is what prevents it; the page test should cover a step that arrives while an approval shows.
- **Small windows.** At 360 × 480 with two cards, the conversation can shrink to nothing. The cards and the dock matter more, so that is accepted; the attention area scrolls inside.
- **`light-dark()`** is already in use, so it works in the three web views tested. `color-mix()` (the pulse) is new: check it on WebKitGTK 6, and drop the pulse there if needed.
- **Page test churn.** About a fifth of `user.js` reads `#status` or the server forms. Change the test in the same commit as the view, issue by issue.
- **Earshot and Mouthpiece do not announce themselves yet.** Everything here must look right with nothing found. Real discovery is checked by a person, once Homelab has deployed the servers.
- **Two windows.** The developer window must not keep the app alive or stop it from hiding to the tray: only the main window's close hides, and the developer window closes for real.

## 11. Issues

Milestone M7, issues #0030 to #0037, in that order.
