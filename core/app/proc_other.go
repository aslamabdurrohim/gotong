//go:build !unix

package app

import "os/exec"

func ownGroup(cmd *exec.Cmd) {}
