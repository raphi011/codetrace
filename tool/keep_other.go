//go:build !unix

package main

import (
	"context"
	"os/exec"
)

// kept is an agent that ends when ctx does. What it started, and an agent whose codetrace is killed,
// aren't reached here.
func kept(ctx context.Context, _, bin string, args []string) (cmd *exec.Cmd, start func() error, ended func(), err error) {
	cmd = exec.CommandContext(ctx, bin, args...)
	return cmd, cmd.Start, func() {}, nil
}

func keep([]string) { die("keep is for codetrace serve") }
