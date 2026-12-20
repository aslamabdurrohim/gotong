package codeagent

// Args returns the claude arguments for one job. The job itself goes in on
// standard input, so a job that starts with "-" can't be read as a flag.
// private are more folders to keep Claude Code out of (Gotong's data
// folder, which holds secrets.json).
func Args(s Settings, private ...string) []string {
	return ArgsIn(s, "", private...)
}
