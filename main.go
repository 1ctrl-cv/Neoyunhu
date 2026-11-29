// Command neoyunhu is a terminal user interface client for the Yunhu (云湖)
// social platform. Current version implements login (email/password and SMS
// verification code) plus the account overview home screen.
//
// Build for Windows and Linux:
//
//	go build -o neoyunhu .
//	GOOS=linux GOARCH=amd64 go build -o neoyunhu-linux .
//
// Usage:
//
//	neoyunhu                  # start the TUI
//	neoyunhu -version         # print version
//	neoyunhu -config FILE     # use a custom config file
//	neoyunhu -server URL      # point at another API server (debug/mock)
//	neoyunhu -debug           # write HTTP/WebSocket debug logs
package main

//go:generate go run ./tools/winicon

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"neoyunhu/internal/api"
	"neoyunhu/internal/cache"
	"neoyunhu/internal/config"
	"neoyunhu/internal/logging"
	"neoyunhu/internal/tui"
)

func main() {
	os.Exit(run())
}

// run is the real main. It returns an exit code instead of calling os.Exit so
// deferred cleanup (flushing the log file) still runs.
func run() (code int) {
	var (
		showVersion = flag.Bool("version", false, "打印版本号并退出")
		configPath  = flag.String("config", "", "配置文件路径（默认: ~/.neoyunhu/config.json）")
		serverURL   = flag.String("server", "", "API 服务器地址（默认: "+api.DefaultBaseURL+"）")
		debugLog    = flag.Bool("debug", false, "记录 HTTP/WebSocket 调试日志")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("Neoyunhu %s\n", tui.Version)
		fmt.Printf("  commit: %s\n", tui.Commit)
		fmt.Printf("  built:  %s\n", tui.BuildTime)
		fmt.Printf("  go:     %s %s/%s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return 0
	}

	if initErr := logging.Init(*debugLog); initErr != nil {
		fmt.Fprintf(os.Stderr, "日志提示: %v\n", initErr)
	} else {
		defer logging.Close()
		if logging.IsFallback() {
			fmt.Fprintf(os.Stderr, "日志提示: 主目录不可写，日志已改用临时文件 %s\n", logging.Path())
		}
		logging.Info("启动 Neoyunhu %s (commit %s, %s/%s, server=%s)",
			tui.Version, tui.Commit, runtime.GOOS, runtime.GOARCH, serverOrDefault(*serverURL))
	}

	defer func() {
		if r := recover(); r != nil {
			logging.Error("程序 panic: %v\n%s", r, debug.Stack())
			fmt.Fprintf(os.Stderr, "程序崩溃: %v\n", r)
			code = 1
		}
	}()

	server := *serverURL
	if server == "" {
		server = envAPIBase()
	}

	store, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "配置提示: %v\n", err)
		if store == nil {
			return 1
		}
	}
	if runtime.GOOS == "windows" && !pathUnderHome(store.Path) {
		fmt.Fprintln(os.Stderr, "安全提示: Windows 上 0600 权限位不生效；自定义配置路径不在用户主目录下，请自行限制目录访问权限。")
	}

	client := api.New(store.Data.DeviceID)
	if server != "" {
		client.BaseURL = server
	}

	// Keep the media cache bounded; this runs in the background so startup is
	// not delayed by a large cache directory.
	cache.PruneAsync(cache.DefaultMaxBytes)

	// Windows Console Host needs two adjustments:
	//   - it scrolls when a frame exactly fills the window, so keep one row free
	//     so the header stays visible and repaints stay aligned;
	//   - with a CJK font it draws East Asian "ambiguous" characters (ellipsis,
	//     middle dot, arrows, Cyrillic, …) two cells wide while lipgloss counts
	//     one, which would wrap every affected frame line. Probe the console and
	//     let the layout compensate.
	if runtime.GOOS == "windows" {
		tui.SetTerminalHeightInset(1)
		widthMode := tui.DetectConsoleWidthMode()
		tui.SetConsoleWidthMode(widthMode)
		logging.Info("控制台单元格宽度模式: ambiguous-wide=%v box-wide=%v", widthMode.AmbiguousWide, widthMode.BoxWide)
	}

	program := tea.NewProgram(tui.New(client, store), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, runErr := program.Run(); runErr != nil {
		logging.Error("程序运行失败: %v", runErr)
		fmt.Fprintf(os.Stderr, "程序运行失败: %v\n", runErr)
		return 1
	}
	logging.Info("正常退出")
	return 0
}

// envAPIBase returns the API base URL override. NEOYUNHU_API_BASE is the
// current name; NEOYHCHAT_API_BASE and YHCHAT_API_BASE are still accepted for
// older shells.
func envAPIBase() string {
	for _, name := range []string{"NEOYUNHU_API_BASE", "NEOYHCHAT_API_BASE", "YHCHAT_API_BASE"} {
		if value := os.Getenv(name); value != "" {
			return value
		}
	}
	return ""
}

// serverOrDefault returns the configured API base URL for logging.
func serverOrDefault(configured string) string {
	if configured != "" {
		return configured
	}
	if env := envAPIBase(); env != "" {
		return env
	}
	return api.DefaultBaseURL
}

// pathUnderHome reports whether path resides inside the user's home directory.
func pathUnderHome(path string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || path == "" {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(home, absPath)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
