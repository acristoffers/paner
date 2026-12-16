# paner

Runs the shell steps described in YAML files, in parallel as their dependencies allow, in a
terminal UI inspired by lazygit: the steps on the left, the details and output of the selected
one on the right.

It is meant for install scripts and the like: many steps, some depending on others, some asking
questions, some needing sudo, some to skip on some machines. Instead of a wall of scrolling output,
you see at a glance what runs, what finished, what was skipped and why, and what failed, with its
output a keystroke away.

```
╭─ Machine Installer ─────────────────────────────╮╭─ Details ───────────────────────────────────────╮
│ ✓ Setup                                     4ms ││ Find the machine (machine)                      │
│ ✓ Install packages                         5.8s ││ ✓ succeeded                                     │
│ ⠼ Set up docker                            1.0s ││ 9.5s · exit 0                                   │
│ ◌ Set up the Jetson shell only for Jetson… 2ms  │╰─────────────────────────────────────────────────╯
│ ✓ Create swap                              1.5s │╭─ Output (2 lines) ──────────────────────────────╮
│ ? Set the time zone                        2.1s ││ Looking up the machine database…                │
│ ✗ Flaky download exit code 1               1.0s ││ Installing Simulator (SIM-0000)                 │
│ ⊘ Install the download needs flaky, whic…       ││                                                 │
╰─────────────────────────────────────────────────╯╰─────────────────────────────────────────────────╯
 ✓ 4  ✗ 1  ⠼ 1  ? 1  ◌ 1  ⊘ 1               tab: focus · r/x/s: retry/cancel/skip · e: log · ?: help
```

## Installation

```bash
go install github.com/acristoffers/paner@latest
```

or with nix:

```bash
nix profile install github:acristoffers/paner
```

## Usage

```bash
paner                      # runs ./paner.yml (or ./paner.yaml)
paner path/to/dir          # runs dir/paner.yml, or every YAML file in dir
paner a.yml b.yml          # runs both, as one set of steps
paner --only docker        # runs docker and the steps it needs
paner --yes                # answers every question that has a default with it
paner --set SWAP_SIZE=8GB  # answers the SWAP_SIZE question
paner --no-tui             # prints the output line by line (the default without a terminal)
paner validate             # checks the files without running anything
paner list                 # prints the steps by dependency level
```

Without a terminal, or with `--no-tui`, paner prints each line of output prefixed by its step,
asks questions on the terminal if there is one, and fails the questions it cannot ask. Either way
it ends with a summary, one line per step, and exits with 1 if a step failed. The full output of
every step is kept in `$XDG_STATE_HOME/paner/NAME/TIME/` (`--log-dir` to change it).

Try it with the demo, which needs no root:

```bash
paner examples/demo
```

### Keys

| Key                        | Action                                               |
| :------------------------- | :--------------------------------------------------- |
| `j`/`k`, arrows            | select a step, or scroll the output                  |
| `tab`, `h`/`l`             | switch between the steps and the output              |
| `g`/`G`                    | first/last step, or top/bottom of the output         |
| `ctrl+d`/`ctrl+u`          | scroll the output by half a page                     |
| `f`                        | follow the output                                    |
| `/`                        | filter the steps                                     |
| `p`, `enter`               | answer the waiting questions (`esc` puts one aside)  |
| `r`                        | run the selected step again, and the steps it blocked |
| `x`                        | cancel the selected step                             |
| `s`                        | skip the selected step, if it has not started        |
| `e`                        | open the log of the selected step in `$PAGER`        |
| `q`                        | quit, stopping the running steps after asking        |

## Writing steps

```yaml
name: Machine Installer
max_parallel: 4                 # default: the number of CPUs
shell: [bash, -euo, pipefail]   # the default; runs each script

env:                            # exported to every step; ${PANER_DIR} is this file's directory
  PROJECT_PATH: ${PANER_DIR}/../..

vars:                           # computed once, in order, before any step runs
  HAS_APT: command -v apt-get >/dev/null && echo yes || echo no
  IS_JETSON: '[[ -f /etc/nv_tegra_release ]] && echo yes || echo no'

preamble: |                     # put before every inline script, and in $PANER_PREAMBLE
  all-installed() { for p; do dpkg -s "$p" &>/dev/null || return 1; done; }

include: [steps/*.yml]          # relative to this file

steps:
  - id: apt                     # default: the name, lowercased with dashes
    name: Install packages
    description: Shown in the details pane.
    privileged: true            # may use sudo
    locks: [dpkg]               # steps sharing a lock never run at the same time
    conditions:                 # all must succeed for the step to run
      - run: '[[ $HAS_APT == yes ]]'
        reason: no apt          # shown next to the skipped step
        else: skip              # skip (default) or fail
    done_if: all-installed curl git jq   # succeeds → "up to date", nothing runs
    run: sudo apt-get install -y curl git jq

  - id: swap
    needs: [apt]                # waits for apt; blocked if apt fails
    privileged: true
    done_if: '[ -f /swap ]'
    prompts:
      - var: SWAP_SIZE          # the answer, exported to the script
        type: choose
        header: Swap size
        options: [2GB, 4GB, 8GB, 16GB]
        default: 8GB
    script: scripts/swap.sh     # instead of run; relative to this file
    timeout: 5m
    allow_failure: true         # steps needing it still run if it fails
```

Steps run as soon as the steps they need are done, up to `max_parallel` at once. A step that is
skipped or up to date counts as done; a step that fails blocks the steps that need it, unless it
has `allow_failure`. Steps run in the directory of their file, or in `dir`.

A directory given on the command line stands for its `paner.yml`; without one, for all its YAML
files, in name order. Step ids are global: `needs` can name steps of other files.

### Prompts

Prompts are asked before the script runs, in the order given. Types: `confirm`, `input`,
`password`, `choose` and `filter` (choose by typing, for long lists).

```yaml
prompts:
  - var: RECONFIGURE
    type: confirm
    header: Reconfigure the VPN?
    default: false
    when: nmcli -t -f type connection show | grep -qx vpn   # only asked if this succeeds
    "no": {then: done, reason: kept the current VPN}        # ends the step without running it
  - var: VPN_FILE
    type: choose
    header: VPN file
    options_from: find ~ -maxdepth 1 -name '*.ovpn'        # one option per line
    empty: {then: skip, reason: no VPN file found}         # when there is nothing to choose
  - var: TIMEZONE
    type: filter
    options_from: timedatectl list-timezones
    default_from: timedatectl show --property=Timezone --value
  - var: MODE
    type: choose
    options:
      - {label: Crossover cable, value: crossover, script: scripts/crossover.sh}  # runs instead of the step's script
      - {label: DHCP, value: dhcp}
      - {label: Leave as is, then: skip}
```

An answer can end the step (`then: done`, `skip` or `fail`, with an optional `reason`) or replace
its script (`run` or `script`). A variable that is already set in the environment, or with
`--set`, answers its prompt: install scripts keep working unattended.

### From inside a script

Steps find `paner` first in their `PATH`. Its helpers mirror [gum](https://github.com/charmbracelet/gum),
so porting a gum script is mostly replacing `gum` with `paner prompt`:

```bash
paner prompt confirm "Use the machine database?" --default=yes   # exit 0 for yes, 1 for no
name=$(paner prompt input --header Hostname --value "$(hostname)")
pw=$(paner prompt input --password --header Password)
size=$(paner prompt choose --header "Swap size" --selected 8GB 2GB 4GB 8GB)
tz=$(timedatectl list-timezones | paner prompt filter --header "Time zone")

paner status note "requires restart"   # shown next to the step
paner status skip "no modem found"     # the step ends as skipped (when it exits 0)
paner status fail "VIN not found"      # the step ends as failed, even if it exits 0
paner set MACHINE=rover                # exported to the steps that need this one
```

The questions show in the TUI like the declared ones. Outside paner, `paner prompt` asks on the
terminal, so the scripts still run on their own.

Steps also get `PANER_STEP` (their id), `PANER_DIR` (the directory of their file),
`PANER_PREAMBLE` (a file holding the preamble, to `source` from script files) and `PANER_LOG_DIR`.

### sudo

Steps that use sudo declare it with `privileged: true`. paner asks the password once, before the
first of them starts, checks it, and gives it to sudo when they need it (through `SUDO_ASKPASS`),
so sudo never writes to the screen. The password stays in memory, for the run only. If sudo needs
no password, paner asks none. In the other steps, `sudo` fails at once and says the step is not
privileged.

## Themes

`--list-themes` lists the built-in themes, `--theme` selects one or a YAML theme file, and
`--dump-theme` prints one as YAML, to start your own.

## License

[MPL 2.0](LICENSE)
