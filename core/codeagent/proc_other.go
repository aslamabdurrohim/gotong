//go:build !unix

package codeagent

import "os/exec"

func ownGroup(cmd *exec.Cmd) {}
