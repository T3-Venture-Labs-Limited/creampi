# Configuration

creampi keeps its own settings separate from Pi's. Most of them are on the Settings screen (`F2`); everything the
screen can change is also in `config.json`, which you may edit by hand. A missing file means the defaults.

## `config.json`

Location: `~/.config/creampi/config.json` (`$XDG_CONFIG_HOME/creampi/config.json` when set).

| Key | Values | Default | Effect |
|-----|--------|---------|--------|
| `theme` | `charm`, `omarchy`, a pack, or the name of a file in the themes folder | `charm` | Colours. `omarchy` follows the desktop theme. The packs and your own files are in [Themes](#themes). `--ui-theme` overrides it for one run |
| `reducedMotion` | `true` / `false` | `false` | Replaces animation with static markers |
| `images` | `auto`, `on`, `off` | `auto` | How pictures show. `off` shows a marker only. Takes effect at the next start |
| `notifications` | `true` / `false` | `true` | Desktop notifications while the terminal is unfocused |
| `terminalProgress` | `true` / `false` | on in Ghostty, WezTerm, Windows Terminal and ConEmu when not inside tmux or screen; off elsewhere | Show on the terminal's tab or taskbar entry that the agent is working, waiting for you or stopped on an error (OSC 9;4). `true` sends it to any terminal; one that does not know the sequence may show a notification instead |
| `mouse` | `true` / `false` | `true` | Capture the mouse. Off lets the terminal handle it, so a plain drag selects with the terminal |
| `toolDensity` | `compact`, `balanced`, `verbose` | `balanced` | How much of a tool's output the chat shows. Failed calls always show their error |
| `foldTurns` | `true` / `false` | `true` | Fold a finished turn's tool rows into one summary line |
| `cursor.shape` | `bar`, `block`, `underline` | `bar` | The prompt cursor's shape |
| `cursor.blink` | `true` / `false` | `true` | Whether it blinks (reduced motion turns it off) |
| `cursor.color` | `theme`, `terminal` | `theme` | Use the theme's accent, or keep the terminal's cursor colour |
| `glyphs` | `unicode`, `nerd` | `unicode` | The icons for kinds of things: a tool's kind in the chat and a sidebar section. `unicode` draws none (what creampi always drew); `nerd` adds one for each and needs a Nerd Font in its "Mono" variant. Also Settings › Appearance › *Icons*; shows at once |
| `modeLineGlyphs` | `powerline`, `plain` | `powerline` | Separators on the mode line at the bottom. `powerline` needs a patched (Nerd) font; `plain` uses spaces |
| `models.subscriptions` | list of provider ids | the providers this profile signed in to with `/login` | Providers you pay a subscription for: the model picker lists them first. creampi reads which ones from the profile's `auth.json` (OAuth sign-ins), keeping only each provider's name and kind, never a credential. A list here replaces that |
| `models.fallback` | list of provider ids | `openrouter` | Providers kept for what no subscription offers: listed last, and a model another provider also offers is hidden (`a` shows it) |
| `models.restrictedTo` | object | none | For a fallback provider, the model families it is for (a model whose id contains one of them), for example `{"opencode-go": ["glm", "kimi"]}`. Nothing is restricted unless you say so |
| `worktrees.branchPrefix` | string | none | Put before a new worktree's branch name: `"me"` makes `me/fix-login`. Empty makes `fix-login` |
| `worktrees.base` | string | the remote's default branch | The start point offered for a new worktree, for example `origin/develop` |
| `sessionTitles.off` | `true` / `false` | `false` | Turn the short session titles off (see *Session titles* in the usage guide) |
| `sessionTitles.model` | `provider/id` | the session's model | The model that writes the titles. A small, fast one is enough, for example `openrouter/deepseek/deepseek-chat` |
| `healthFile` | path | none | A JSON file an outside health check writes, `{"generated_at": "…", "alerts": [{"level": "error", "text": "…"}]}`. At start its errors and warnings go to `/notifications` (prefixed `health check:`), plus a warning when the file is more than two days old. `~` and a relative path are taken from your home folder. creampi only reads it: it runs no check and contacts no server |
| `open.urls` | `system`, `terminal-browser` | `system` | What `o` and `gx` open a link in: the system's browser (`xdg-open`, or `open` on macOS), or terminal-browser in tmux |
| `open.split` | `right`, `down` | `right` | Where a pane for a file or link opens in tmux: beside creampi, or below it |
| `agentGuide` | `true` / `false` | `true` | Give the agent a short note in its system prompt that it runs in creampi, and a skill named `creampi` that says how to update, extend and report problems the creampi way. `false` gives neither. Also Settings › Appearance › *Agent guide*; applies the next time creampi starts a session |
| `trace.annotator` | a name | made on the first save | The name your Langfuse scores are saved under, so saving again replaces your own score and never a colleague's. The first save makes one from your login name and four random hex digits and writes it here |
| `compact` | `true` / `false` | `false` | Start with the one-line header instead of the sidebar (`ctrl+b` toggles) |
| `profiles` | object | none | Extra Pi profiles, see below. `creampi profiles add` writes this for you |
| `extensions.keepUI` | list of extension names | none | Extensions whose own commands, status lines and widgets you want to keep, although creampi replaces their UI (for example `["pi-powerline-footer"]`). `creampi doctor` and Settings › Packages name the replaced ones |
| `shell.agents` | object | built-ins | Agent CLIs that *Spawn an agent* can start |

## Themes

Besides `charm` (the default) and `omarchy` (your desktop theme's colours), a theme is a terminal colour scheme:
sixteen palette colours, a foreground and a background.

**Built in:** `catppuccin-latte`, `catppuccin-mocha`, `dracula`, `everforest-dark`, `github-dark`, `github-light`,
`gruvbox-dark`, `gruvbox-light`, `kanagawa`, `nord`, `one-dark`, `rose-pine`, `solarized-dark` and `tokyonight`.

**Your own:** put a scheme file in `~/.config/creampi/themes/` (the `themes` folder beside `config.json`). Its name,
without the extension and in lower case, is the theme's name: `Ayu Mirage.conf` is the theme `ayu mirage`. Two formats
are read:

- Ghostty's theme format, which the [iTerm2-Color-Schemes](https://github.com/mbadolato/iTerm2-Color-Schemes)
  collection ships for several hundred schemes (its `ghostty/` folder; Ghostty installs the same files):

  ```text
  palette = 1=#f38ba8
  palette = 2=#a6e3a1
  ...
  background = #1e1e2e
  foreground = #cdd6f4
  ```

- an Omarchy `colors.toml` (`accent = "#7aa2f7"`, `foreground = …`, `red = …`).

A file named as a built-in pack replaces it; `charm` and `omarchy` cannot be replaced. A file that cannot be used
falls back to `charm` with a note saying why.

The picker (*Themes* in the commands dialog, or Settings → Appearance → *Theme*) lists them all; the choice applies
at once and is saved.

creampi does not paint the background: it draws on your terminal's. So pick the scheme your terminal uses, or at
least one as dark or as light. From a scheme creampi takes the accents (blue, magenta, cyan, red, yellow, green).
The levels of text (subtle, muted, faint) and the borders are mixed from the scheme's foreground and background,
each as dim as it can be and still be read, because a scheme's own greys are often too dim for text.

Example:

```json
{
  "theme": "charm",
  "toolDensity": "balanced",
  "cursor": { "shape": "bar", "blink": true },
  "profiles": {
    "dev": {
      "agentDir": "/work/dev-pi",
      "env": { "PI_MEMORY_DIR": "/work/dev-pi/mem" },
      "dir": "/work/dev"
    },
    "client": { "launcher": "~/bin/client-pi" }
  },
  "extensions": { "keepUI": ["pi-powerline-footer"] },
  "shell": {
    "agents": {
      "mytool": { "command": "mytool", "args": ["--fast"] }
    }
  }
}
```

A shell agent's `command` and fixed `args` start the program, and the prompt (if any) is appended as the last
argument.

### Profiles

A profile has a name, an agent folder (`PI_CODING_AGENT_DIR`), the environment it sets and the folder it usually
starts in. creampi finds them in this order and lists each name once:

1. the default profile, `~/.pi/agent`, named `default`;
2. executables on `PATH` named `pi-*` that are launcher scripts: a text file that mentions `PI_CODING_AGENT_DIR` and
   starts `pi` by name, however it does so (`exec pi "$@"`, `pi "$@"`, `command pi`, the variable on the same line).
   A launcher profile is named after its script; `--profile` also accepts the name of the agent folder it sets.
   Anything else is neither run nor listed;
3. folders under `~/.pi/profiles/` not already found;
4. the `profiles` object above, either an agent folder (`agentDir`, `env`, `dir`) or a launcher script of any name
   and place (`launcher`). A config entry overrides a discovered profile of the same name.

For a launcher, creampi runs the script against a stand-in `pi` that records the environment and the folder, with no
input, and stops it after a few seconds. A launcher that fails or hangs is listed as unavailable with the reason and
is never started. A launcher that starts Pi by an absolute path or through `npx` cannot be read this way (the stand-in
only catches `pi` on `PATH`) and is listed as unavailable, pointing to `creampi profiles add`.

#### Adding a profile creampi cannot find

A setup you start through a shell alias, a launcher with another name, or an agent folder anywhere else is added once:

```sh
creampi profiles add work --agent-dir ~/work-pi                 # what your alias sets PI_CODING_AGENT_DIR to
creampi profiles add work --agent-dir ~/work-pi --dir ~/code --env WORK_MODE=1
creampi profiles add client --launcher ~/bin/client-pi          # probed like a pi-* launcher
creampi profiles remove work
```

`add` checks the profile before saving (the folder exists, or the launcher probes), refuses a name that already
exists unless you give `--force`, and changes only the `profiles` object of `config.json`. `remove` only removes
entries of that object; for a launcher or a folder it says which file makes it a profile.

Order of authority when starting: `--profile` beats `PI_CODING_AGENT_DIR`, which beats the list. `--here`, or
`PI_IDE_HERE` in the environment, keeps the current folder instead of the profile's usual one. A folder that no longer
exists falls back to the current one with a notice.

### Over SSH

`xdg-open` and `open` run on the machine creampi runs on, so over SSH `system` starts a browser on the remote machine,
where you cannot see it. Inside tmux on that machine, choose `terminal-browser` (it draws in your terminal; it has to be
installed there). A file opens in your editor on the remote machine in a tmux pane, which works the same over SSH. This
has not been tried over a real SSH connection.

## What the Settings screen writes

Settings are scoped. Choose where a change applies, then **Apply** once; Pi is reloaded once.

| Scope | Written to |
|-------|-----------|
| This session | Nothing on disk. creampi re-sends the change after an Apply or a restart |
| This project | `<project>/.pi/settings.json` (Pi reads it only for a trusted project) |
| The whole profile | The profile's `settings.json` |
| creampi's own look and feel | `~/.config/creampi/config.json` |
| Subagent overrides | `subagents.agentOverrides.<name>` in user or project Pi settings, pi-subagents' own override layer |

Agent changes use the same files and override layer as pi-subagents, so plain Pi sees them too, and one reset undoes
them. A saved change is picked up at the next subagent launch; there is no Apply for it. Pi settings and agent files
are written only when you save, and never without showing the change first.

## Environment variables

| Variable | Used by | Effect |
|----------|---------|--------|
| `CREAMPI_TIMING=1` | creampi | Log the duration of every UI step, draw and key wait to `debug.log`. Off by default |
| `PI_CODING_AGENT_DIR` | Pi, creampi | The Pi profile to use. creampi uses it as is, without probing launchers |
| `PI_IDE_HERE` | launchers, creampi | Keep the current folder |
| `PI_SUBAGENTS_TEMP_ROOT` | pi-subagents, creampi | Where subagent runs keep their state. creampi reads it to build the fleet |
| `XDG_CONFIG_HOME`, `XDG_STATE_HOME` | creampi | Move `config.json` and the state folder |
| `LIVE_*`, `CREAMPI_TEST_TMP` | scripts, tests | Fixtures for the live-check script and test scratch folder; see the [development guide](development.md) |

`CREAMPI_SOCK` and `CREAMPI_TOKEN` are set by creampi for the companion extension only. They are not for you and are
never passed on to tools or subagents.

## Secrets

Each profile's secret environment variables live in `~/.local/state/creampi/secrets/<key>.env` (the state folder honours
`XDG_STATE_HOME`), folder mode `700`, file mode `600`, in dotenv syntax: `KEY=value`, an optional `export `, `#` comments,
single or double quoted values (double quotes understand `\n`, `\"`, `\\`), no `$VAR` expansion; `KEY=` means unset. A value
may be up to 8 KB and the file up to 64 KB. The key is `default` for the default agent folder (`~/.pi/agent`) however it was
reached, and otherwise the agent folder's name (cut to letters, digits, `.`, `_`, `-`) plus a short hash of its path, so
renaming a launcher never moves it (a file an older creampi filed under the profile's name is still used). See
[Usage: Secrets](usage.md#secrets-credentials-for-the-agent-per-profile). Nothing in `config.json` is needed. The file is
outside Pi's agent folder, so a backup or sync of the agent folder does not pick it up; it is plain text, so keep it out of
anything you publish.

## Files creampi writes

| Path | Contents |
|------|----------|
| `~/.local/bin/creampi` | The binary (`creampi install`) |
| `~/.local/share/creampi/creampi-bridge.ts` | The companion extension, loaded only when creampi starts Pi |
| `~/.local/share/creampi/skills/<version>/creampi/SKILL.md` | The `creampi` skill for that build, written at each start (private: folders 0700, file 0600). One folder per version, left in place; delete the old ones whenever you like |
| `~/.config/creampi/config.json` | Your settings |
| `<profile>/settings.json.creampi-backup-<time>` | A copy of a profile's Pi settings, made beside it by `creampi extensions install` before it installs anything. Delete it whenever you like |
| `~/.local/state/creampi/debug.log` | A private (0600) log, capped in size with one rotation. Holds Pi's exit status and last stderr lines after a crash, and UI timings when `CREAMPI_TIMING=1`. May hold fragments of extension output |
| `~/.local/state/creampi/last-profile` | The profile you used last, shown under the cursor in the list |
| `~/.local/state/creampi/package-updates.json` | A cache of which packages have newer versions |
| `~/.local/state/creampi/btw/` | Temporary context files for side questions (created 0600) |

creampi also writes a small lock file beside each session it has open (`<session>.jsonl.creampi.lock`; Pi's own
session listing never sees it), so two creampi windows cannot drive one session. It never writes session entries
itself. Plain Pi and its own files (sessions, settings, memory) belong to Pi and are changed only through Pi or the
Settings screen.
