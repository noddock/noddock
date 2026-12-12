package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"sync"
	"time"
)

// ============================================================================
// 用途：Terminal Create/Read 节点启动后台服务器（如 web server），按需增量读输出。
// 与 Terminal 的区别：
//   - Terminal：stdout 用 bufio.Reader（阻塞读行，python 节点请求-响应用）。
//   - TerminalServer：stdout 用 StdoutBuf（后台 goroutine 收集，非阻塞增量读，Read 节点用）。
//
// 生命周期同 Terminal：run 结束不杀，重跑（同 name）销毁旧进程，project 关闭统一销毁。
// ============================================================================

type TerminalServer struct {
	Cmd       *exec.Cmd
	Stdin     io.WriteCloser
	Stderr    *bytes.Buffer // 后台 goroutine 收集（带上限）
	StdoutBuf *bytes.Buffer // stdout 后台 goroutine 收集（带上限）；Read 节点非阻塞增量读

	id       string // 资源标识（= 资源表 key）
	mu       sync.Mutex
	wmu      sync.Mutex // 串行化 stdin 写
	stdoutMu sync.Mutex // 串行化 StdoutBuf/Stderr 读-清（Read 节点）
	closed   bool
	done     chan struct{} // 进程退出时关闭
}

// ID 返回资源标识（= 资源表 key）。
func (t *TerminalServer) ID() string { return t.id }

// Done 返回进程退出信号（退出时关闭）。
func (t *TerminalServer) Done() <-chan struct{} {
	return t.done
}

// ReadStdout 非阻塞取 stdout 收集内容（stdout+stderr 合并，按到达顺序），取后清空（增量读，类似 job_output）。
func (t *TerminalServer) ReadStdout() string {
	t.stdoutMu.Lock()
	defer t.stdoutMu.Unlock()
	out := t.StdoutBuf.String()
	t.StdoutBuf.Reset()
	if t.Stderr.Len() > 0 {
		if out != "" {
			out += "\n"
		}
		out += t.Stderr.String()
		t.Stderr.Reset()
	}
	return out
}

// WriteLine 串行化写一行到 stdin（多 pump 并发安全）。
func (t *TerminalServer) WriteLine(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	t.wmu.Lock()
	defer t.wmu.Unlock()

	_, err = t.Stdin.Write(data)
	return err
}

// Close 销毁进程：关 stdin（EOF，server 可优雅退出）→ 宽限期后 SIGKILL 进程组。幂等。
func (t *TerminalServer) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.mu.Unlock()

	_ = t.Stdin.Close()
	select {
	case <-t.done:
		return nil
	case <-time.After(500 * time.Millisecond):
	}
	if t.Cmd.Process != nil {
		killTerminalProcessGroup(t.Cmd.Process.Pid)
		_ = t.Cmd.Process.Kill()
	}
	return nil
}

// Alive 报告进程是否还在。
func (t *TerminalServer) Alive() bool {
	if t.Cmd.Process == nil {
		return false
	}
	return processAlive(t.Cmd.Process.Pid)
}

// newTerminalServerFromCmd 把已创建的 *exec.Cmd 包装成常驻 TerminalServer（stdin 管道 +
// stdout/stderr 后台收集 + done 通道）。stdout 由后台 goroutine 独占读，写入 StdoutBuf（带上限）。
func newTerminalServerFromCmd(cmd *exec.Cmd, id string) (*TerminalServer, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	// 进程自然退出时回收（防僵尸）；Close 不负责 Wait。
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	// 收集 stderr（带上限）。
	stderrBuf := &bytes.Buffer{}
	go func() {
		buf := make([]byte, 4096)
		total := 0
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				total += n
				if total <= terminalStderrCap {
					stderrBuf.Write(buf[:n])
				}
			}
			if err != nil {
				return
			}
		}
	}()

	// 收集 stdout（带上限）。后台 goroutine 独占读 stdout 管道，写入 StdoutBuf。
	stdoutBuf := &bytes.Buffer{}
	go func() {
		buf := make([]byte, 4096)
		total := 0
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				total += n
				if total <= terminalStderrCap {
					stdoutBuf.Write(buf[:n])
				}
			}
			if err != nil {
				return
			}
		}
	}()

	return &TerminalServer{
		Cmd:       cmd,
		Stdin:     stdin,
		Stderr:    stderrBuf,
		StdoutBuf: stdoutBuf,
		id:        id,
		done:      done,
	}, nil
}

// NewTerminalServer 以 shell 启动常驻后台服务器（unix: sh -c / windows: cmd.exe /c，工作目录 dir），返回资源。
func NewTerminalServer(dir, command, id string) (*TerminalServer, error) {
	cmd := NewShellCmd(context.Background(), command, dir)
	return newTerminalServerFromCmd(cmd, id)
}
