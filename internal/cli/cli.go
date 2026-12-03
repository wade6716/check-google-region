package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wade6716/check-google-region/internal/config"
	"github.com/wade6716/check-google-region/internal/detector"
	"github.com/wade6716/check-google-region/internal/notifier"
	"github.com/wade6716/check-google-region/internal/storage"
)

// Options holds parsed CLI arguments.
type Options struct {
	Check       bool
	IPv4Only    bool
	IPv6Only    bool
	TestEmail   bool
	Status      bool
	Force       bool
	Daemon      bool
	Interval    int
	IntervalSet bool
	Proxy       string
	Insecure    bool
	Verbose     bool
}

// AlertNotifier defines the notification interface used by CLI orchestration.
type AlertNotifier interface {
	SendStackAlert(p notifier.StackAlertParams) bool
	SendStartupNotification(p notifier.StartupNotificationParams) bool
}

// ParseArgs parses CLI arguments supporting both short and long flags.
func ParseArgs(args []string) (Options, error) {
	var opts Options
	fs := flag.NewFlagSet("check-google-region", flag.ContinueOnError)
	fs.SetOutput(os.Stdout)

	fs.Usage = func() {
		printUsage(fs.Output())
	}

	fs.BoolVar(&opts.Check, "c", false, "仅检测当前地区和公网 IP 并打印，不修改状态、不发送通知 (Dry Run)")
	fs.BoolVar(&opts.Check, "check", false, "仅检测当前地区和公网 IP 并打印，不修改状态、不发送通知 (Dry Run)")
	fs.BoolVar(&opts.IPv4Only, "4", false, "仅检测 IPv4 栈")
	fs.BoolVar(&opts.IPv4Only, "ipv4-only", false, "仅检测 IPv4 栈")
	fs.BoolVar(&opts.IPv6Only, "6", false, "仅检测 IPv6 栈")
	fs.BoolVar(&opts.IPv6Only, "ipv6-only", false, "仅检测 IPv6 栈")
	fs.BoolVar(&opts.TestEmail, "t", false, "发送一封测试告警邮件，快速排查 SMTP 账号和授权码是否配置有效")
	fs.BoolVar(&opts.TestEmail, "test-email", false, "发送一封测试告警邮件，快速排查 SMTP 账号和授权码是否配置有效")
	fs.BoolVar(&opts.Status, "s", false, "查看本地缓存的上次检测状态与最后更新时间")
	fs.BoolVar(&opts.Status, "status", false, "查看本地缓存的上次检测状态与最后更新时间")
	fs.BoolVar(&opts.Force, "f", false, "强制发送通知并刷新状态文件（无论地区是否发生变动）")
	fs.BoolVar(&opts.Force, "force", false, "强制发送通知并刷新状态文件（无论地区是否发生变动）")
	fs.BoolVar(&opts.Daemon, "d", false, "以常驻守护模式运行（支持 Docker 或无需 crontab 的环境）")
	fs.BoolVar(&opts.Daemon, "daemon", false, "以常驻守护模式运行（支持 Docker 或无需 crontab 的环境）")

	intervalVal := -1
	fs.IntVar(&intervalVal, "i", -1, "守护模式下的检测周期秒数 (默认 3600 秒 / 1 小时)")
	fs.IntVar(&intervalVal, "interval", -1, "守护模式下的检测周期秒数 (默认 3600 秒 / 1 小时)")

	fs.StringVar(&opts.Proxy, "p", "", "指定本次检测使用的代理地址 (例如 http://127.0.0.1:7890)")
	fs.StringVar(&opts.Proxy, "proxy", "", "指定本次检测使用的代理地址 (例如 http://127.0.0.1:7890)")
	fs.BoolVar(&opts.Insecure, "insecure", false, "跳过 SSL 证书合法性验证 (不推荐在生产使用)")
	fs.BoolVar(&opts.Verbose, "v", false, "输出详细的调试日志")
	fs.BoolVar(&opts.Verbose, "verbose", false, "输出详细的调试日志")

	if err := fs.Parse(args); err != nil {
		return opts, err
	}

	if intervalVal >= 0 {
		opts.Interval = intervalVal
		opts.IntervalSet = true
	}

	return opts, nil
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "用法: check-google-region [选项]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "监控 Google/YouTube IP 区域变更及送中 (CN) 状态检测工具 (支持 IPv4 / IPv6 双栈独立探测)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "选项:")
	fmt.Fprintln(w, "  -c, --check          仅检测当前地区和公网 IP 并打印，不修改状态、不发送通知 (Dry Run)")
	fmt.Fprintln(w, "  -4, --ipv4-only      仅检测 IPv4 栈")
	fmt.Fprintln(w, "  -6, --ipv6-only      仅检测 IPv6 栈")
	fmt.Fprintln(w, "  -t, --test-email     发送一封测试告警邮件，快速排查 SMTP 账号和授权码是否配置有效")
	fmt.Fprintln(w, "  -s, --status         查看本地缓存的上次检测状态与最后更新时间")
	fmt.Fprintln(w, "  -f, --force          强制发送通知并刷新状态文件（无论地区是否发生变动）")
	fmt.Fprintln(w, "  -d, --daemon         以常驻守护模式运行（支持 Docker 或无需 crontab 的环境）")
	fmt.Fprintln(w, "  -i, --interval SEC   守护模式下的检测周期秒数 (默认 3600 秒 / 1 小时，也支持环境变量 CHECK_INTERVAL / INTERVAL)")
	fmt.Fprintln(w, "  -p, --proxy URL      指定本次检测使用的代理地址 (例如 http://127.0.0.1:7890)")
	fmt.Fprintln(w, "      --insecure       跳过 SSL 证书合法性验证 (不推荐在生产使用)")
	fmt.Fprintln(w, "  -v, --verbose        输出详细的调试日志")
	fmt.Fprintln(w, "  -h, --help           显示帮助信息")
}

func printStackCheck(res detector.StackResult) {
	fmt.Printf("\n[%s 栈]\n", res.Family)
	if res.Available {
		country := res.Country
		if country == "" {
			country = "未知"
		}
		ip := res.PublicIP
		if ip == "" {
			ip = "未能获取"
		}
		fmt.Println("* 状态: 正常可达")
		fmt.Printf("* 检测国家代码: %s\n", country)
		fmt.Printf("* 出口公网 IP : %s\n", ip)
		fmt.Printf("* 判定来源端点: %s\n", res.Source)
	} else {
		fmt.Println("* 状态: 未配置 / 不可达")
	}
}

func formatCountrySummary(checked bool, res detector.StackResult, unavailableLabel string) string {
	if !checked {
		return "跳过"
	}
	if !res.Available {
		return unavailableLabel
	}
	if res.Country == "" {
		return "未知 (检测失败)"
	}
	return res.Country
}

func buildStartupStackState(checked bool, res detector.StackResult, oldStack storage.StackState, nowISO string) storage.StackState {
	if !checked {
		return oldStack
	}
	if res.Available {
		ip := res.PublicIP
		if ip == "" {
			ip = storage.StrVal(oldStack.IP)
		}
		return storage.StackState{
			Country:   storage.StrPtr(res.Country),
			IP:        storage.StrPtr(ip),
			UpdatedAt: storage.StrPtr(nowISO),
		}
	}
	if oldStack.Country != nil || oldStack.UpdatedAt != nil {
		return storage.StackState{
			Country:   nil,
			IP:        nil,
			UpdatedAt: storage.StrPtr(nowISO),
		}
	}
	return storage.StackState{}
}

func evaluateStack(
	stackName string,
	family detector.IPFamily,
	checked bool,
	res detector.StackResult,
	oldStack storage.StackState,
	nowISO string,
	det detector.Detector,
	noti AlertNotifier,
	dualSummary *notifier.DualStatus,
	force bool,
) (storage.StackState, bool) {
	if !checked || !res.Available {
		return oldStack, false
	}

	oldCountry := storage.StrVal(oldStack.Country)
	newCountry := res.Country
	oldWasError := oldStack.Country == nil && oldStack.UpdatedAt != nil

	ip := res.PublicIP
	if ip == "" {
		ip = storage.StrVal(oldStack.IP)
	}

	updatedStack := storage.StackState{
		Country:   storage.StrPtr(newCountry),
		IP:        storage.StrPtr(ip),
		UpdatedAt: storage.StrPtr(nowISO),
	}

	if newCountry == oldCountry && !force {
		return updatedStack, false
	}

	// Debounce verification for any change (including US -> None and None -> new country)
	if !force {
		if !det.VerifyChange(newCountry, family, 3*time.Second) {
			fmt.Printf("[!] %s 二次复测不一致，疑似网络波动，放弃告警。\n", stackName)
			preserved := storage.StackState{
				Country:   oldStack.Country,
				IP:        storage.StrPtr(ip),
				UpdatedAt: oldStack.UpdatedAt,
			}
			return preserved, true
		}
	}

	oldDisp := oldCountry
	if oldDisp == "" {
		if oldWasError {
			oldDisp = "检测失败"
		} else {
			oldDisp = "未知"
		}
	}
	newDisp := newCountry
	if newDisp == "" {
		newDisp = "None (检测失败)"
	}

	switch {
	case force && newCountry == oldCountry:
		fmt.Printf("[*] 强制发送 %s 状态通知: %s...\n", stackName, newDisp)
	case oldWasError && newCountry != "":
		fmt.Printf("[+] %s 检测恢复，获取到新结果: %s -> %s，发送通知...\n", stackName, oldDisp, newDisp)
	default:
		fmt.Printf("[!] 发现 %s 地区变更: %s -> %s，发送告警...\n", stackName, oldDisp, newDisp)
	}

	sentOK := noti.SendStackAlert(notifier.StackAlertParams{
		StackName:   stackName,
		OldCountry:  oldCountry,
		NewCountry:  newCountry,
		PublicIP:    res.PublicIP,
		Source:      res.Source,
		DualStatus:  dualSummary,
		OldWasError: oldWasError,
	})

	if !sentOK {
		fmt.Printf("[!] %s 通知发送失败，保留上次状态以便下次重试。\n", stackName)
		preserved := storage.StackState{
			Country:   oldStack.Country,
			IP:        storage.StrPtr(ip),
			UpdatedAt: oldStack.UpdatedAt,
		}
		return preserved, true
	}

	return updatedStack, true
}

// RunCycle executes a single dual-stack detection and notification cycle.
func RunCycle(
	cfg config.Config,
	store *storage.StateManager,
	det detector.Detector,
	noti AlertNotifier,
	opts Options,
	isStartup bool,
) int {
	_ = cfg
	now := time.Now()
	timeTag := now.Format("15:04:05")
	nowISO := now.Format(time.RFC3339)

	hostname, _ := os.Hostname()
	loadedState := store.Load()
	lastState := loadedState
	if lastState == nil {
		lastState = &storage.RegionState{Hostname: storage.StrPtr(hostname)}
	}

	checkV4 := !opts.IPv6Only
	checkV6 := !opts.IPv4Only

	v4Res := detector.StackResult{Family: detector.FamilyIPv4}
	if checkV4 {
		v4Res = det.DetectStack(detector.FamilyIPv4, true)
	}
	v6Res := detector.StackResult{Family: detector.FamilyIPv6}
	if checkV6 {
		v6Res = det.DetectStack(detector.FamilyIPv6, true)
	}

	v4IP := "无"
	v4Source := "none"
	if checkV4 && v4Res.Available {
		if v4Res.PublicIP != "" {
			v4IP = v4Res.PublicIP
		}
		if v4Res.Source != "" {
			v4Source = v4Res.Source
		}
	}
	v6IP := "无"
	v6Source := "none"
	if checkV6 && v6Res.Available {
		if v6Res.PublicIP != "" {
			v6IP = v6Res.PublicIP
		}
		if v6Res.Source != "" {
			v6Source = v6Res.Source
		}
	}

	dualSummary := notifier.DualStatus{
		IPv4: notifier.StackSummary{
			Country: formatCountrySummary(checkV4, v4Res, "不可达"),
			IP:      v4IP,
			Source:  v4Source,
		},
		IPv6: notifier.StackSummary{
			Country: formatCountrySummary(checkV6, v6Res, "不可达/未配置"),
			IP:      v6IP,
			Source:  v6Source,
		},
	}

	v4Disp := "跳过"
	if checkV4 {
		v4Disp = fmt.Sprintf("%s (%s)", dualSummary.IPv4.Country, dualSummary.IPv4.IP)
	}
	v6Disp := "跳过"
	if checkV6 {
		v6Disp = fmt.Sprintf("%s (%s)", dualSummary.IPv6.Country, dualSummary.IPv6.IP)
	}
	fmt.Printf("[%s] 检测完成 | IPv4: %s | IPv6: %s\n", timeTag, v4Disp, v6Disp)

	// On daemon startup or very first run with no persisted state, send a startup notification
	if isStartup || loadedState == nil {
		if isStartup {
			fmt.Println("[*] 程序启动检测完成，正在发送启动通知...")
		} else {
			fmt.Println("[+] 首次运行检测完成，正在发送初始状态通知...")
		}

		sentOK := noti.SendStartupNotification(notifier.StartupNotificationParams{
			DualStatus:  dualSummary,
			CheckV4:     checkV4,
			CheckV6:     checkV6,
			V4Country:   v4Res.Country,
			V6Country:   v6Res.Country,
			V4Available: v4Res.Available,
			V6Available: v6Res.Available,
		})

		if sentOK {
			newState := &storage.RegionState{
				IPv4:     buildStartupStackState(checkV4, v4Res, lastState.IPv4, nowISO),
				IPv6:     buildStartupStackState(checkV6, v6Res, lastState.IPv6, nowISO),
				Hostname: storage.StrPtr(hostname),
			}
			store.Save(newState)
		} else {
			fmt.Println("[!] 启动通知发送失败，保留原有状态以便下次重试。")
		}

		return 0
	}

	// Regular cycle: evaluate IPv4 and IPv6 independently
	newV4State, v4HadEvent := evaluateStack(
		"IPv4",
		detector.FamilyIPv4,
		checkV4,
		v4Res,
		lastState.IPv4,
		nowISO,
		det,
		noti,
		&dualSummary,
		opts.Force,
	)

	newV6State, v6HadEvent := evaluateStack(
		"IPv6",
		detector.FamilyIPv6,
		checkV6,
		v6Res,
		lastState.IPv6,
		nowISO,
		det,
		noti,
		&dualSummary,
		opts.Force,
	)

	newState := &storage.RegionState{
		IPv4:     newV4State,
		IPv6:     newV6State,
		Hostname: storage.StrPtr(hostname),
	}
	store.Save(newState)

	if !v4HadEvent && !v6HadEvent {
		fmt.Println("[OK] 双栈地区均未发生变动。")
	}

	return 0
}

// Run is the main CLI entrypoint returning the process exit code.
func Run(args []string) int {
	opts, err := ParseArgs(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	config.LoadDotEnv(".env")
	cfg := config.FromEnv()
	if opts.Proxy != "" {
		cfg.Proxy = opts.Proxy
	}
	if opts.Insecure {
		cfg.InsecureSSL = true
	}

	store := storage.NewStateManager(cfg.StateFile)
	det := detector.NewRegionDetector(cfg.Proxy, cfg.InsecureSSL, opts.Verbose)
	noti := notifier.NewNotifier(cfg, opts.Verbose)

	// 1. Action: View cached status (--status)
	if opts.Status {
		state := store.Load()
		fmt.Printf("[*] 状态文件路径: %s\n", store.StateFile)
		if state != nil {
			fmt.Printf("- 服务器主机名: %s\n", fallback(storage.StrVal(state.Hostname), "未知"))
			fmt.Println("\n[IPv4 记录]")
			fmt.Printf("* 记录地区: %s\n", fallback(storage.StrVal(state.IPv4.Country), "无"))
			fmt.Printf("* 记录 IP  : %s\n", fallback(storage.StrVal(state.IPv4.IP), "无"))
			fmt.Printf("* 更新时间: %s\n", fallback(storage.StrVal(state.IPv4.UpdatedAt), "无"))
			fmt.Println("\n[IPv6 记录]")
			fmt.Printf("* 记录地区: %s\n", fallback(storage.StrVal(state.IPv6.Country), "无/未配置"))
			fmt.Printf("* 记录 IP  : %s\n", fallback(storage.StrVal(state.IPv6.IP), "无"))
			fmt.Printf("* 更新时间: %s\n", fallback(storage.StrVal(state.IPv6.UpdatedAt), "无"))
		} else {
			fmt.Println("[!] 当前暂无历史状态记录。")
		}
		return 0
	}

	// 2. Action: Send test notification (--test-email)
	if opts.TestEmail {
		fmt.Println("[*] 正在准备发送测试告警通知...")
		v4Res := det.DetectStack(detector.FamilyIPv4, true)
		v6Res := det.DetectStack(detector.FamilyIPv6, true)

		primary := v6Res
		if v4Res.Available {
			primary = v4Res
		}
		detectedCountry := primary.Country
		if detectedCountry == "" {
			detectedCountry = "TEST"
		}

		dualSummary := notifier.DualStatus{
			IPv4: notifier.StackSummary{
				Country: fallback(v4Res.Country, "不可达"),
				IP:      fallback(v4Res.PublicIP, "无"),
			},
			IPv6: notifier.StackSummary{
				Country: fallback(v6Res.Country, "不可达/未配置"),
				IP:      fallback(v6Res.PublicIP, "无"),
			},
		}

		ok := noti.SendStackAlert(notifier.StackAlertParams{
			StackName:  "双栈测试",
			OldCountry: "TEST",
			NewCountry: detectedCountry,
			PublicIP:   primary.PublicIP,
			Source:     primary.Source,
			IsTest:     true,
			DualStatus: &dualSummary,
		})
		if ok {
			return 0
		}
		return 1
	}

	// 3. Action: Dry Run (--check)
	if opts.Check {
		fmt.Println("[*] 正在检测当前网络出口的 Google 区域与公网 IP (双栈独立探测)...")
		if !opts.IPv6Only {
			v4Res := det.DetectStack(detector.FamilyIPv4, true)
			printStackCheck(v4Res)
		}
		if !opts.IPv4Only {
			v6Res := det.DetectStack(detector.FamilyIPv6, true)
			printStackCheck(v6Res)
		}
		return 0
	}

	// 4. Action: Daemon mode (--daemon or DAEMON_MODE=true)
	isDaemon := opts.Daemon || cfg.DaemonMode
	if isDaemon {
		interval := cfg.Interval
		if opts.IntervalSet && opts.Interval > 0 {
			interval = opts.Interval
		}
		return RunDaemon(context.Background(), interval, func(isStartup bool) {
			RunCycle(cfg, store, det, noti, opts, isStartup)
		})
	}

	// 5. Standard action: Single-run check (Crontab)
	return RunCycle(cfg, store, det, noti, opts, false)
}

// RunDaemon executes cycleFn immediately with isStartup=true, then repeats every interval seconds
// until cancelled or interrupted by SIGINT/SIGTERM.
func RunDaemon(parentCtx context.Context, intervalSec int, cycleFn func(isStartup bool)) int {
	if intervalSec <= 0 {
		intervalSec = 3600
	}
	fmt.Printf("[*] 启动常驻双栈守护模式，检测间隔: %d 秒 (按 Ctrl+C 退出)...\n", intervalSec)

	ctx, stop := signal.NotifyContext(parentCtx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	isStartup := true
	for {
		cycleFn(isStartup)
		isStartup = false

		timer := time.NewTimer(time.Duration(intervalSec) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			fmt.Println("\n[*] 收到停止信号，监控守护进程已安全退出。")
			return 0
		case <-timer.C:
		}
	}
}

func fallback(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
