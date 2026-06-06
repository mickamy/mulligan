package hook

// Zsh returns the zsh preexec hook snippet, meant to be installed with
// eval "$(mulligan hook zsh)" in .zshrc.
//
// $3 is the fully expanded command text, so aliases of destructive
// commands are seen in their expanded form. stderr is silenced to keep
// the prompt clean; run mulligan snap by hand to diagnose problems.
func Zsh() string {
	//nolint:dupword // add-zsh-hook legitimately appears on consecutive lines
	return `# mulligan: snapshot files before destructive commands
_mulligan_preexec() {
  command mulligan snap --cmd "$3" 2>/dev/null
}
autoload -Uz add-zsh-hook
add-zsh-hook preexec _mulligan_preexec
`
}
