package main

import (
	"fmt"
	"io"
)

func printCompletion(shell string, stdout, stderr io.Writer) int {
	switch shell {
	case "zsh":
		fmt.Fprint(stdout, zshCompletion)
		return 0
	case "bash":
		fmt.Fprint(stdout, bashCompletion)
		return 0
	default:
		fmt.Fprintf(stderr, "envdiff: unsupported shell %q (supported: zsh, bash)\n", shell)
		return 2
	}
}

const zshCompletion = `#compdef envdiff

_envdiff_snapshots() {
  local cache_dir
  if [[ "$OSTYPE" == darwin* ]]; then
    cache_dir="$HOME/Library/Caches/envdiff"
  else
    cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}/envdiff"
  fi
  local -a snaps
  if [[ -d "$cache_dir" ]]; then
    snaps=( "$cache_dir"/*.json(N:t:r) )
  fi
  if (( ${#snaps} > 0 )); then
    _describe -t snapshots 'saved snapshot' snaps
  fi
}

_envdiff() {
  local context state state_descr line
  typeset -A opt_args

  _arguments -C \
    '(- *)-version[Print version and exit]' \
    '(- *)-h[Show help]' \
    '(- *)-help[Show help]' \
    '(- *)-completion[Print shell completion script]:shell:(zsh bash)' \
    '-json[Output structured JSON]' \
    '-no-tools[Skip tool version probes]' \
    '1: :->cmd' \
    '*:: :->args'

  case "$state" in
    cmd)
      local -a commands
      commands=(
        'save:Save current shell snapshot'
        'show:Display current or saved snapshot'
        'list:List all saved snapshots'
        'rm:Delete a saved snapshot'
      )
      _describe -t commands 'envdiff command' commands
      _envdiff_snapshots
      ;;
    args)
      case "$words[1]" in
        save|show|rm)
          _envdiff_snapshots
          ;;
        list)
          return 0
          ;;
        *)
          _envdiff_snapshots
          ;;
      esac
      ;;
  esac
}

_envdiff "$@"
`

const bashCompletion = `_envdiff() {
  local cur prev opts cmds cache_dir snaps
  COMPREPLY=()
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"
  opts="-json -no-tools -completion -version -help"
  cmds="save show list rm"

  if [[ "$OSTYPE" == darwin* ]]; then
    cache_dir="$HOME/Library/Caches/envdiff"
  else
    cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}/envdiff"
  fi

  snaps=""
  if [[ -d "$cache_dir" ]]; then
    for f in "$cache_dir"/*.json; do
      [[ -e "$f" ]] || continue
      snaps="$snaps $(basename "$f" .json)"
    done
  fi

  case "$prev" in
    -completion)
      COMPREPLY=( $(compgen -W "zsh bash" -- "$cur") )
      return 0
      ;;
  esac

  if [[ "$cur" == -* ]]; then
    COMPREPLY=( $(compgen -W "$opts" -- "$cur") )
    return 0
  fi

  case "${COMP_WORDS[1]}" in
    save|show|rm)
      COMPREPLY=( $(compgen -W "$snaps" -- "$cur") )
      return 0
      ;;
    list)
      return 0
      ;;
  esac

  if [[ "$COMP_CWORD" -eq 1 ]]; then
    COMPREPLY=( $(compgen -W "$cmds $snaps" -- "$cur") )
    return 0
  fi

  COMPREPLY=( $(compgen -W "$snaps" -- "$cur") )
}

complete -F _envdiff envdiff
`
