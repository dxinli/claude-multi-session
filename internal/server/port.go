package server

import (
	"errors"
	"fmt"
	"net"
	"strings"
)

// PortInUseError explains an EADDRINUSE failure with platform checks.
type PortInUseError struct {
	Addr string
	Err  error
}

func (e *PortInUseError) Error() string {
	port := e.Addr
	if _, p, err := net.SplitHostPort(e.Addr); err == nil {
		port = p
	}
	return fmt.Sprintf(`无法监听 %s：端口已被占用。

在 WSL 中检查占用进程：
  ss -ltnp 'sport = :%s'

如果 WSL 里看不到占用者，可能是 WSL 镜像网络（networkingMode=Mirrored）在 Windows 侧占用了该端口。
在 Windows PowerShell 中检查：
  Get-NetTCPConnection -LocalPort %s

处理：改用配置文件中的其他 port（或命令行 --port），并同时确认 Windows 侧没有保留该端口。
服务不会自动递增端口。

原始错误: %v`, e.Addr, port, port, e.Err)
}

// Listen binds addr, translating an address-in-use error into PortInUseError.
func Listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		var opErr *net.OpError
		if errors.As(err, &opErr) && opErr.Err != nil && isAddrInUse(opErr.Err) {
			return nil, &PortInUseError{Addr: addr, Err: err}
		}
		return nil, err
	}
	return ln, nil
}

func isAddrInUse(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "EADDRINUSE") ||
		strings.Contains(msg, "Only one usage")
}
