package ai

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gappd-dev/gappd/internal/processgroup"
)

// agentStreamLimit covers event wrappers and echoed prompts around one answer.
const agentStreamLimit = 64 * 1024 * 1024

var errStreamTooLong = errors.New("agent stream is too long")

// agentStream is one running agent process that Gappd reads line by line.
// Canceling its context stops the whole process group and ends the read.
type agentStream struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	pipe   io.Closer
	out    *bufio.Reader
	read   int
	cancel context.CancelFunc
	exited chan struct{}
	killed chan struct{}
	once   sync.Once
	err    error
}

// openStream starts the agent. A nil prompt keeps stdin open for the caller.
func (c cli) openStream(ctx context.Context, dir string, args []string, prompt *string) (*agentStream, error) {
	cmd := c.command(dir, args...)
	stream := &agentStream{cmd: cmd, exited: make(chan struct{}), killed: make(chan struct{})}
	if prompt != nil {
		cmd.Stdin = strings.NewReader(*prompt)
	} else {
		in, err := cmd.StdinPipe()
		if err != nil {
			return nil, fmt.Errorf("open %s input: %w", c.name, err)
		}
		stream.in = in
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open %s output: %w", c.name, err)
	}
	stream.pipe, stream.out = out, bufio.NewReader(out)
	cmd.WaitDelay = agentKillGrace
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", c.name, err)
	}
	ctx, stream.cancel = context.WithTimeout(ctx, agentCompletionTimeout)
	context.AfterFunc(ctx, stream.kill)
	return stream, nil
}

func (s *agentStream) kill() {
	defer close(s.killed)
	select {
	case <-s.exited:
		return
	default:
		_ = processgroup.Signal(s.cmd, syscall.SIGTERM)
	}
	timer := time.NewTimer(agentKillGrace)
	defer timer.Stop()
	select {
	case <-s.exited:
	case <-timer.C:
	}
	// Also after the agent itself exits: a helper it started can ignore SIGTERM, and one that left
	// the group can hold the output open, which would block the reader.
	_ = processgroup.Signal(s.cmd, syscall.SIGKILL)
	_ = s.pipe.Close()
}

func (s *agentStream) readLine() ([]byte, error) {
	line, err := s.out.ReadBytes('\n')
	s.read += len(line)
	if s.read > agentStreamLimit {
		return nil, errStreamTooLong
	}
	if err == io.EOF && len(bytes.TrimSpace(line)) > 0 {
		return line, nil
	}
	return line, err
}

// wait returns the exit status. Call it only after the last read.
func (s *agentStream) wait() error {
	s.once.Do(func() {
		s.err = s.cmd.Wait()
		close(s.exited)
	})
	return s.err
}

// close stops the process if it still runs, and reaps it.
func (s *agentStream) close() {
	if s.in != nil {
		_ = s.in.Close()
	}
	s.cancel()
	_ = s.wait()
	<-s.killed
}

// draftParser reads one agent's event lines and keeps the answer so far.
type draftParser interface {
	// line reports whether the answer changed.
	line([]byte) (bool, error)
	text() string
	// finish reports whether the agent ended with a complete answer.
	finish() error
}

// streamDraftLines runs an agent that exits after one answer. Its errors never
// quote output, because agents echo the prompt in their event streams.
func (c cli) streamDraftLines(ctx context.Context, dir string, args []string, prompt string, parser draftParser, onText func(string)) error {
	stream, err := c.openStream(ctx, dir, args, &prompt)
	if err != nil {
		return err
	}
	defer stream.close()
	for {
		line, err := stream.readLine()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read %s draft: %w", c.name, err)
		}
		changed, err := parser.line(line)
		if err != nil {
			return err
		}
		if changed {
			onText(parser.text())
		}
	}
	if err := stream.wait(); err != nil {
		return fmt.Errorf("%s draft failed: %w", c.name, err)
	}
	return parser.finish()
}
