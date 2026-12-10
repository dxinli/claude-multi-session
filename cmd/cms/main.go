// Command cms is the claude-multi-session service.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/dxinli/claude-multi-session/internal/claude"
	"github.com/dxinli/claude-multi-session/internal/config"
	"github.com/dxinli/claude-multi-session/internal/server"
	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/terminal"
	"github.com/dxinli/claude-multi-session/internal/tmux"
	"github.com/dxinli/claude-multi-session/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	var (
		portFlag     = flag.Int("port", 0, "监听端口（覆盖配置文件）")
		addrFlag     = flag.String("addr", "0.0.0.0", "监听地址")
		socketFlag   = flag.String("socket", "", "tmux socket 名（覆盖默认 cms，便于手工验收隔离）")
		stateDirFlag = flag.String("state-dir", "", "状态目录（覆盖配置文件，便于手工验收隔离）")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfgDir, err := config.Dir()
	if err != nil {
		return err
	}
	cfgPath := filepath.Join(cfgDir, "config.json")
	cfg, created, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("加载配置失败: %w", err)
	}
	if created {
		fmt.Fprintf(os.Stderr, "已创建配置 %s（权限 0600）。\n登录 token:\n  %s\n", cfgPath, cfg.Token)
	}
	if *portFlag != 0 {
		cfg.Port = *portFlag
	}
	if *stateDirFlag != "" {
		cfg.StateDir = *stateDirFlag
	}
	socket := tmux.Socket
	if *socketFlag != "" {
		socket = *socketFlag
	}

	tmuxConf := filepath.Join(cfgDir, "tmux.conf")
	if err := writeFileIfMissing(tmuxConf, tmux.DefaultConfigFile); err != nil {
		return err
	}

	claudePath, err := claude.ResolvePath(cfg.ClaudePath)
	if err != nil {
		logger.Error("找不到 claude，会话将无法创建", "err", err)
	} else if claudePath != cfg.ClaudePath {
		cfg.ClaudePath = claudePath
		if err := config.Save(cfgPath, cfg); err != nil {
			logger.Error("保存配置失败", "err", err)
		}
	}

	runner := &tmux.Runner{
		SocketName: socket,
		ConfigPath: tmuxConf,
	}
	mgr, err := session.NewManager(session.Options{
		Runner:      runner,
		StateDir:    cfg.StateDir,
		ProjectsDir: cfg.ProjectsDir,
		Logger:      loggerAdapter{logger},
		ClaudePath:  cfg.ClaudePath,
		// Hooks always call back over loopback, even though the page listener
		// is 0.0.0.0: the endpoint rejects non-loopback callers.
		HookBaseURL: fmt.Sprintf("http://127.0.0.1:%d", cfg.Port),
	})
	if err != nil {
		return fmt.Errorf("初始化会话管理失败: %w", err)
	}
	if err := mgr.Reconcile(context.Background()); err != nil {
		// Serving with possibly stale Session states is better than not starting;
		// the error names the tmux failure.
		logger.Error("启动对账失败，会话列表可能不反映 tmux", "err", err)
	}
	mgr.StartMaintenance()

	termMgr, err := terminal.NewManager(terminal.Options{
		Runner:   runner,
		StateDir: cfg.StateDir,
		Logger:   loggerAdapter{logger},
	})
	if err != nil {
		return fmt.Errorf("初始化终端管理失败: %w", err)
	}
	if err := termMgr.Reconcile(context.Background()); err != nil {
		logger.Error("终端对账失败，终端列表可能不反映 tmux", "err", err)
	}

	webFS, err := fs.Sub(web.FS, ".")
	if err != nil {
		return err
	}
	srv, err := server.New(&cfg, mgr, webFS, logger, termMgr)
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("%s:%d", *addrFlag, cfg.Port)
	if err := srv.Listen(addr); err != nil {
		var pue *server.PortInUseError
		if errors.As(err, &pue) {
			return pue
		}
		return fmt.Errorf("监听 %s 失败: %w", addr, err)
	}
	logger.Info("服务已启动", "addr", srv.Addr(), "claude", cfg.ClaudePath)
	logger.Info("登录 token", "token", cfg.Token)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve() }()

	select {
	case sig := <-sigCh:
		logger.Info("收到信号，正在关闭", "signal", sig.String())
	case err := <-serveErr:
		if err != nil {
			mgr.Shutdown()
			termMgr.Shutdown()
			return fmt.Errorf("服务异常退出: %w", err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("关闭 HTTP 服务失败", "err", err)
	}
	// tmux sessions keep running: a restart must not lose them.
	mgr.Shutdown()
	termMgr.Shutdown()
	logger.Info("已关闭")
	return nil
}

func writeFileIfMissing(path, content string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o600)
}

type loggerAdapter struct{ l *slog.Logger }

func (a loggerAdapter) Info(msg string, args ...any)  { a.l.Info(msg, args...) }
func (a loggerAdapter) Error(msg string, args ...any) { a.l.Error(msg, args...) }
