//go:build unix

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// kept is an agent that ends with all it started: when ctx does, and also when codetrace is
// killed and can't see to it. So codetrace keep stands between them. It holds the end of a pipe
// that closes with this process, whatever happens to it. ended is for when its output is read.
func kept(ctx context.Context, self, bin string, args []string) (cmd *exec.Cmd, start func() error, ended func(), err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, err
	}
	cmd = exec.CommandContext(ctx, self, append([]string{"keep", bin}, args...)...)
	cmd.ExtraFiles = []*os.File{r}
	group(cmd)
	read := make(chan bool)
	cmd.Cancel = func() error {
		w.Close()
		select {
		case <-read:
		case <-time.After(time.Second):
			kill(cmd)
		}
		return nil
	}
	start = func() error {
		err := cmd.Start()
		r.Close()
		if err != nil {
			w.Close()
		}
		return err
	}
	return cmd, start, func() { close(read); w.Close() }, nil
}

// keep is what kept starts.
func keep(args []string) {
	if len(args) == 0 {
		die("keep is for codetrace serve")
	}
	syscall.CloseOnExec(3)
	lease := os.NewFile(3, "lease")
	adopt()
	c := exec.Command(args[0], args[1:]...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	must(c.Start())
	go func() {
		io.Copy(io.Discard, lease)
		endAll(true)
		os.Exit(1)
	}()
	err := c.Wait()
	endAll(false)
	if e := (*exec.ExitError)(nil); errors.As(err, &e) && e.ExitCode() > 0 {
		os.Exit(e.ExitCode())
	}
	must(err)
}
