_envdiff() {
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
