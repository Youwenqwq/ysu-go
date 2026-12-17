package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/term"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
	"github.com/Youwenqwq/ysu-go/jwmobile"
	"github.com/Youwenqwq/ysu-go/jwxt"
	"github.com/Youwenqwq/ysu-go/ldxt"
	"github.com/Youwenqwq/ysu-go/cxcypt"
	"github.com/Youwenqwq/ysu-go/xgxt"
	"github.com/Youwenqwq/ysu-go/xkjs"
)

// Populated via -ldflags "-X main.version=..." at build time.
var (
	version = "dev"
	commit  = ""
	date    = ""
)

func versionString() string {
	v := strings.TrimSpace(version)
	if v == "" || v == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			v = info.Main.Version
		}
	}
	v = strings.TrimPrefix(v, "v")
	if v == "" {
		v = "dev"
	}

	label := v
	if v != "dev" {
		label = "v" + v
	}

	var meta []string
	if commit != "" {
		meta = append(meta, commit)
	}
	if date != "" {
		meta = append(meta, date)
	}
	if len(meta) > 0 {
		return fmt.Sprintf("%s (%s)", label, strings.Join(meta, ", "))
	}
	return label
}

type globalOpts struct {
	jsonOut  bool
	rawOut   bool
	credPath string
	delayMs  int
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	g := globalOpts{
		credPath: cas.DefaultCredentialPath(),
		delayMs:  100,
	}

	// Allow global flags before or after the subcommand.
	rawArgs := os.Args[1:]
	var preFlags []string
	subIdx := -1
	for i := 0; i < len(rawArgs); i++ {
		arg := rawArgs[i]
		if !strings.HasPrefix(arg, "-") {
			subIdx = i
			break
		}
		if arg == "-h" || arg == "--help" || arg == "-v" || arg == "--version" {
			subIdx = i
			break
		}
		preFlags = append(preFlags, arg)
		if (arg == "-cred" || arg == "--cred" || arg == "-delay" || arg == "--delay") && i+1 < len(rawArgs) {
			i++
			preFlags = append(preFlags, rawArgs[i])
		}
	}
	if subIdx < 0 {
		printUsage()
		os.Exit(1)
	}
	sub := rawArgs[subIdx]
	rest := append(preFlags, rawArgs[subIdx+1:]...)

	if sub == "-h" || sub == "--help" || sub == "help" {
		printUsage()
		return
	}
	if sub == "version" || sub == "--version" || sub == "-v" {
		fmt.Printf("ysu %s — A Go CLI for Yanshan University services.\nBirD Dream! It's YsuGO!!!!!\n", versionString())
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	var err error
	var out any

	switch sub {
	case "login":
		out, err = cmdLogin(ctx, rest, &g)
	case "status":
		out, err = cmdStatus(ctx, rest, &g)
	case "logout":
		out, err = cmdLogout(ctx, rest, &g)
	case "student":
		out, err = cmdStudent(ctx, rest, &g)
	case "grades":
		out, err = cmdGrades(ctx, rest, &g)
	case "gpa":
		out, err = cmdGPA(ctx, rest, &g)
	case "schedule":
		out, err = cmdSchedule(ctx, rest, &g)
	case "exams":
		out, err = cmdExams(ctx, rest, &g)
	case "completion":
		out, err = cmdCompletion(ctx, rest, &g)
	case "warnings":
		out, err = cmdWarnings(ctx, rest, &g)
	case "xgxt":
		out, err = cmdXGXT(ctx, rest, &g)
	case "cxcypt":
		out, err = cmdCXCYPT(ctx, rest, &g)
	case "ldxt":
		out, err = cmdLDXT(ctx, rest, &g)
	case "xkjs":
		out, err = cmdXKJS(ctx, rest, &g)
	case "mobile":
		out, err = cmdMobile(ctx, rest, &g)
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", sub)
		printUsage()
		os.Exit(2)
	}

	if err != nil {
		if g.jsonOut {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": false, "error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
		}
		os.Exit(1)
	}

	if out == nil {
		return
	}

	if !g.rawOut && g.jsonOut {
		out = stripRawFields(out)
	}

	if g.jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
	} else if g.rawOut {
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
	} else {
		formatHuman(os.Stdout, out)
	}
}

func stripRawFields(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return v
	}
	return pruneRaw(generic)
}

func pruneRaw(v any) any {
	switch x := v.(type) {
	case map[string]any:
		delete(x, "raw")
		delete(x, "cells")
		for k, val := range x {
			x[k] = pruneRaw(val)
		}
		return x
	case []any:
		for i, val := range x {
			x[i] = pruneRaw(val)
		}
		return x
	default:
		return v
	}
}

func bindGlobalFlags(fs *flag.FlagSet, g *globalOpts) {
	fs.BoolVar(&g.jsonOut, "json", false, "output structured JSON")
	fs.BoolVar(&g.rawOut, "raw", false, "include raw upstream fields in output")
	fs.StringVar(&g.credPath, "cred", g.credPath, "path to CAS credential JSON file")
	fs.IntVar(&g.delayMs, "delay", g.delayMs, "minimum delay between requests in ms")
}

func newCASClient(g globalOpts, loadCred bool) *cas.Client {
	var credPtr *cas.Credential
	if loadCred {
		if c, err := cas.LoadCredentialFile(g.credPath); err == nil {
			credPtr = &c
		}
	}
	return cas.NewClient(credPtr, httpx.WithMinDelay(time.Duration(g.delayMs)*time.Millisecond))
}

func promptLine(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func promptPassword(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func promptMFAMethod() cas.MFAMethod {
	fmt.Fprintln(os.Stderr, "需要二次认证 (MFA)，请选择验证方式:")
	fmt.Fprintln(os.Stderr, "  1) 今日校园动态码 (cpdaily) [默认]")
	fmt.Fprintln(os.Stderr, "  2) 短信验证码 (sms)")
	fmt.Fprintln(os.Stderr, "  3) 微信扫码 (weixin)")
	choice, _ := promptLine("请输入序号 [1-3]: ")
	switch choice {
	case "2", "sms":
		return cas.MFAMethodSMS
	case "3", "weixin":
		return cas.MFAMethodWeixin
	default:
		return cas.MFAMethodCpdaily
	}
}

func cmdLogin(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	user := fs.String("user", os.Getenv("YSU_USERNAME"), "CAS username / student ID")
	pass := fs.String("pass", os.Getenv("YSU_PASSWORD"), "CAS password")
	mfaMethod := fs.String("mfa", "", "MFA method: cpdaily | sms | weixin")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	if *user == "" {
		if g.jsonOut && !term.IsTerminal(int(os.Stdin.Fd())) {
			return nil, fmt.Errorf("username required (--user or YSU_USERNAME)")
		}
		v, err := promptLine("学号/工号: ")
		if err != nil || v == "" {
			return nil, fmt.Errorf("username required")
		}
		*user = v
	}
	if *pass == "" {
		if g.jsonOut && !term.IsTerminal(int(os.Stdin.Fd())) {
			return nil, fmt.Errorf("password required (--pass or YSU_PASSWORD)")
		}
		v, err := promptPassword("密码: ")
		if err != nil || v == "" {
			return nil, fmt.Errorf("password required")
		}
		*pass = v
	}

	client := newCASClient(*g, true)
	if !g.jsonOut {
		fmt.Fprintln(os.Stderr, "正在连接统一身份认证网关...")
	}

	captchaStr := ""
	if capChallenge, err := client.FetchCaptcha(ctx, *user); err == nil && capChallenge != nil {
		tmpFile, ferr := os.CreateTemp("", "ysu-captcha-*.png")
		if ferr == nil {
			_, _ = tmpFile.Write(capChallenge.ImagePNG)
			_ = tmpFile.Close()
			fmt.Fprintf(os.Stderr, "需要图形验证码，图片已保存至: %s\n", tmpFile.Name())
			defer os.Remove(tmpFile.Name())
		}
		if g.jsonOut && !term.IsTerminal(int(os.Stdin.Fd())) {
			return nil, fmt.Errorf("captcha required")
		}
		v, err := promptLine("请输入图形验证码: ")
		if err != nil || v == "" {
			return nil, fmt.Errorf("captcha required")
		}
		captchaStr = v
	}

	step1, err := client.LoginStep1(ctx, *user, *pass, captchaStr)
	if err != nil {
		return nil, err
	}

	var cred cas.Credential
	if step1.Authenticated {
		cred = client.Credential()
	} else if step1.NeedsMFA {
		method := cas.MFAMethod(*mfaMethod)
		if method == "" {
			if g.jsonOut && !term.IsTerminal(int(os.Stdin.Fd())) {
				method = cas.MFAMethodCpdaily
			} else {
				method = promptMFAMethod()
			}
		}

		if method == cas.MFAMethodWeixin {
			wx, err := client.InitiateWechatMFA(ctx)
			if err != nil {
				return nil, err
			}
			confirmURL := "https://open.weixin.qq.com/connect/confirm?uuid=" + wx.UUID
			if qr, qerr := qrcode.New(confirmURL, qrcode.Medium); qerr == nil {
				fmt.Fprintln(os.Stderr, "\n请使用微信扫描下方二维码确认登录:")
				fmt.Fprint(os.Stderr, qr.ToSmallString(false))
			}
			fmt.Fprintf(os.Stderr, "二维码图片链接: %s\n等待扫码...\n", wx.QRImageURL)

			var last *int
			lastStatus := cas.WechatQRStatus("")
			for {
				poll, err := client.PollWechatQR(ctx, wx.UUID, last)
				if err != nil {
					return nil, err
				}
				last = poll.Errcode
				if poll.Status != lastStatus {
					lastStatus = poll.Status
					if poll.Status == cas.WechatQRScanned {
						fmt.Fprintln(os.Stderr, "已扫码，请在手机微信上点击确认...")
					}
				}
				if poll.Status == cas.WechatQRConfirmed {
					cred, err = client.CompleteWechatMFA(ctx, poll.Code, wx.State)
					if err != nil {
						return nil, err
					}
					break
				}
				if poll.Status == cas.WechatQRExpired {
					return nil, fmt.Errorf("WeChat QR code expired")
				}
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(1500 * time.Millisecond):
				}
			}
		} else {
			ch, err := client.RequestMFACode(ctx, *user, method)
			if err != nil {
				return nil, err
			}
			hint := ch.MobileHint
			if hint != "" {
				hint = " (" + hint + ")"
			}
			code, err := promptLine(fmt.Sprintf("已发送 %s 验证码%s，请输入: ", ch.Method, hint))
			if err != nil {
				return nil, err
			}
			cred, err = client.SubmitMFACode(ctx, ch, code)
			if err != nil {
				return nil, err
			}
		}
	}

	if err := cred.SaveFile(g.credPath); err != nil {
		return nil, err
	}
	if g.jsonOut {
		return map[string]any{"ok": true, "credential_file": g.credPath, "cookies": len(cred.Cookies)}, nil
	}
	fmt.Printf("登录成功，凭据已保存至 %s\n", g.credPath)
	return nil, nil
}

func cmdStatus(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	client := newCASClient(*g, true)
	return client.InspectAuthStatus(ctx)
}

func cmdLogout(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	client := newCASClient(*g, true)
	client.Logout(ctx)
	_ = os.Remove(g.credPath)
	if g.jsonOut {
		return map[string]any{"ok": true}, nil
	}
	fmt.Println("已退出登录并清理本地凭据")
	return nil, nil
}

func cmdStudent(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("student", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	return jwxt.NewClient(newCASClient(*g, true)).QueryStudentInfo(ctx)
}

func cmdGrades(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("grades", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	term := fs.String("term", "", "term code e.g. 2025-2026-1")
	course := fs.String("course", "", "fuzzy course name filter")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	return jwxt.NewClient(newCASClient(*g, true)).QueryGrades(ctx, *term, *course)
}

func cmdGPA(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("gpa", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	return jwxt.NewClient(newCASClient(*g, true)).QueryGPAStats(ctx)
}

func cmdSchedule(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("schedule", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	term := fs.String("term", "", "term code")
	date := fs.String("date", "", "query courses on date YYYY-MM-DD")
	noExp := fs.Bool("no-exp", false, "exclude experimental courses")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	jc := jwxt.NewClient(newCASClient(*g, true))
	if *date != "" {
		return jc.QueryCoursesOnDate(ctx, *date, !*noExp)
	}
	return jc.QuerySchedule(ctx, *term, !*noExp)
}

func cmdExams(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("exams", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	term := fs.String("term", "", "term code")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	return jwxt.NewClient(newCASClient(*g, true)).QueryExams(ctx, *term)
}

func cmdCompletion(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("completion", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	detail := fs.Bool("detail", false, "query per-course-group detail")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	jc := jwxt.NewClient(newCASClient(*g, true))
	if *detail {
		return jc.QueryAcademicCompletionDetail(ctx)
	}
	return jc.QueryAcademicCompletion(ctx)
}

func cmdWarnings(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("warnings", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	return jwxt.NewClient(newCASClient(*g, true)).QueryAcademicWarnings(ctx)
}

func cmdXGXT(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("xgxt", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	year := fs.String("year", "", "evaluation year")
	term := fs.String("term", "", "evaluation term")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	xc := xgxt.NewClient(newCASClient(*g, true))
	action := "terms"
	if fs.NArg() > 0 {
		action = fs.Arg(0)
	}
	switch action {
	case "terms":
		return xc.QueryEvaluationTerms(ctx)
	case "result":
		return xc.QueryEvaluationResult(ctx, *year, *term)
	case "radar":
		return xc.QueryEvaluationRadar(ctx, *year, *term)
	case "years":
		return xc.QueryYearScoreStatics(ctx)
	default:
		return nil, fmt.Errorf("unknown xgxt action: %s", action)
	}
}

func cmdCXCYPT(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("cxcypt", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	sc := cxcypt.NewClient(newCASClient(*g, true))
	action := "summary"
	if fs.NArg() > 0 {
		action = fs.Arg(0)
	}
	switch action {
	case "summary":
		return sc.QueryCreditSummary(ctx)
	case "records":
		return sc.QueryCreditRecords(ctx, 1)
	case "competitions":
		return sc.QueryCompetitions(ctx, 1)
	case "activities":
		return sc.QueryActivities(ctx, 1)
	default:
		return nil, fmt.Errorf("unknown cxcypt action: %s", action)
	}
}

func cmdLDXT(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("ldxt", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	lc := ldxt.NewClient(newCASClient(*g, true))
	action := "summary"
	if fs.NArg() > 0 {
		action = fs.Arg(0)
	}
	switch action {
	case "summary":
		return lc.QueryLaborSummary(ctx)
	case "records":
		return lc.QueryLaborRecords(ctx, 1)
	case "enroll":
		return lc.QueryEnrollableActivities(ctx)
	default:
		return nil, fmt.Errorf("unknown ldxt action: %s", action)
	}
}

func cmdMobile(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("mobile", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	mc := jwmobile.NewClient(newCASClient(*g, true))
	return mc.QueryCurrentLesson(ctx)
}

func cmdXKJS(ctx context.Context, args []string, g *globalOpts) (any, error) {
	fs := flag.NewFlagSet("xkjs", flag.ContinueOnError)
	bindGlobalFlags(fs, g)
	name := fs.String("name", "", "name filter")
	account := fs.String("account", "", "student/teacher ID filter")
	college := fs.String("college", "", "college code filter")
	major := fs.String("major", "", "major code filter (students only)")
	grade := fs.String("grade", "", "grade filter (students only)")
	page := fs.Int("page", 1, "page index")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	xc := xkjs.NewClient(newCASClient(*g, true))
	action := "students"
	if fs.NArg() > 0 {
		action = fs.Arg(0)
	}
	switch action {
	case "students":
		return xc.SearchStudents(ctx, xkjs.StudentQuery{
			Name:        *name,
			Account:     *account,
			CollegeCode: *college,
			MajorCode:   *major,
			Grade:       *grade,
			PageIndex:   *page,
		})
	case "teachers":
		return xc.SearchTeachers(ctx, xkjs.TeacherQuery{
			Name:        *name,
			Account:     *account,
			CollegeCode: *college,
			PageIndex:   *page,
		})
	default:
		return nil, fmt.Errorf("unknown xkjs action: %s", action)
	}
}

func printUsage() {
	fmt.Println(`ysu — 燕山大学统一身份认证与教务查询 CLI / SDK

Usage:
  ysu <command> [flags]

Commands:
  login       CAS 登录（支持 --mfa cpdaily|sms|weixin）并持久化凭据
  status      检查当前 CAS 登录态（区分未登录与 MFA）
  logout      登出并清理本地凭据
  student     查询学生基本信息
  grades      查询课程成绩（--term, --course）
  gpa         查询在校学分与绩点统计
  schedule    查询课表（--term, --date YYYY-MM-DD, --no-exp）
  exams       查询考试安排（--term）
  completion  查询学业完成度（--detail）
  warnings    查询学业预警
  xgxt        学工综合测评（terms|result|radar|years）
  cxcypt        双创学分系统（summary|records|competitions|activities）
  ldxt        劳动教育系统（summary|records|enroll）
  xkjs        学科竞赛人员搜索（students|teachers）
  mobile      移动教务当前课程与签到活动
  version     显示版本

Common Flags:
  --json      以 JSON 格式输出
  --raw       在输出中包含上游原始 raw 字段（默认隐藏）
  --cred      CAS 凭据文件路径（默认 ~/.config/ysu-sdk/cas.json）
  --delay     连续请求最小间隔（毫秒，默认 100）`)
}
