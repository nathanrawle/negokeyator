# Export from the current shell so startup files do not have to run again.
negokeyator-export-zsh() {
  {
    print -r -- '@@keymaps'
    bindkey -lL
    local keymap
    for keymap in ${(f)"$(bindkey -l)"}; do
      bindkey -L -M "$keymap"
    done
    print -r -- '@@widgets'
    zle -l -L
  } | command negokeyator import-zsh "$@"
}
