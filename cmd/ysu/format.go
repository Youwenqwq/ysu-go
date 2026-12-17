package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/jwmobile"
	"github.com/Youwenqwq/ysu-go/jwxt"
	"github.com/Youwenqwq/ysu-go/ldxt"
	"github.com/Youwenqwq/ysu-go/cxcypt"
	"github.com/Youwenqwq/ysu-go/xgxt"
	"github.com/Youwenqwq/ysu-go/xkjs"
)

func formatHuman(w io.Writer, v any) {
	switch x := v.(type) {
	case cas.AuthStatus:
		printKV(w, [][2]string{
			{"已认证", boolCN(x.Authenticated)},
			{"需要 MFA", boolCN(x.NeedsMFA)},
		})
	case jwxt.StudentInfo:
		printKV(w, [][2]string{
			{"学号", x.StudentID},
			{"姓名", x.Name},
			{"性别", x.Gender},
			{"学院", x.Department},
			{"专业", x.Major},
			{"班级", x.ClassName},
			{"年级", x.GradeYear},
			{"层次", x.EducationLevel},
			{"学制", x.LengthOfSchool},
			{"校区", x.Campus},
			{"学籍状态", x.StudentStatus},
		})
	case []jwxt.Grade:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无成绩记录")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, g := range x {
			rows = append(rows, []string{
				g.Term, g.CourseName, fmtNum(g.Credits), g.Score, fmtNum(g.GradePoint), g.CourseNature, boolCN(g.IsPass),
			})
		}
		printTable(w, []string{"学期", "课程", "学分", "成绩", "绩点", "性质", "及格"}, rows)
	case jwxt.GPAStats:
		printKV(w, [][2]string{
			{"平均绩点", fmtNum(x.GPA)},
			{"总学分", fmtNum(x.TotalCredits)},
			{"已修学分", fmtNum(x.EarnedCredits)},
			{"课程门数", fmt.Sprint(x.CourseCount)},
			{"不及格门数", fmt.Sprint(x.FailedCount)},
		})
	case []jwxt.Course:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无课程安排")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, c := range x {
			periods := fmt.Sprintf("%d-%d节", c.StartPeriod, c.EndPeriod)
			name := c.CourseName
			if c.IsExperiment {
				name += " [实验]"
			}
			rows = append(rows, []string{
				weekdayCN(c.WeekDay), periods, name, c.Teacher, c.Location, c.WeeksText,
			})
		}
		printTable(w, []string{"星期", "节次", "课程", "教师", "地点", "周次"}, rows)
	case []jwxt.Exam:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无考试安排")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, e := range x {
			timeRange := strings.TrimSpace(e.StartTime + " - " + e.EndTime)
			if e.StartTime == "" && e.EndTime == "" {
				timeRange = "-"
			}
			rows = append(rows, []string{
				e.ExamDate, timeRange, e.CourseName, e.Location, e.SeatNo, e.ExamType,
			})
		}
		printTable(w, []string{"日期", "时间", "课程", "考场", "座位", "类型"}, rows)
	case jwxt.AcademicCompletion:
		printKV(w, [][2]string{
			{"学号", x.StudentID},
			{"方案代码", x.PlanID},
			{"要求学分", fmtNum(x.RequiredCredits)},
			{"已修学分", fmtNum(x.EarnedCredits)},
			{"剩余学分", fmtNum(x.RemainingCredits)},
			{"完成比例", x.CompletionRate},
			{"状态", x.Status},
			{"上次计算", x.LastCalculatedAt},
		})
	case []jwxt.AcademicCompletionGroup:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无学业完成度明细")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, g := range x {
			rows = append(rows, []string{
				g.GroupName, g.Category, fmtNum(g.RequiredCredits), fmtNum(g.EarnedCredits), boolCN(g.Passed), g.Description,
			})
		}
		printTable(w, []string{"课组", "类别", "要求学分", "已修学分", "通过", "说明"}, rows)
	case []jwxt.AcademicWarning:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无学业预警记录")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, a := range x {
			rows = append(rows, []string{a.Term, a.Level, a.Status, a.Reason})
		}
		printTable(w, []string{"学期", "预警等级", "处理状态", "原因"}, rows)
	case []xgxt.EvaluationTerm:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无测评学期")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, t := range x {
			rows = append(rows, []string{t.Year, t.Term, t.Display, boolCN(t.IsDefault)})
		}
		printTable(w, []string{"学年", "学期", "名称", "默认"}, rows)
	case cxcypt.CreditSummary:
		printKV(w, [][2]string{
			{"学号", x.StudentID},
			{"姓名", x.Name},
			{"学院", x.Department},
			{"专业", x.Major},
			{"班级", x.ClassName},
			{"年级", x.GradeYear},
			{"成绩", x.Grade},
			{"双创总学分", fmtNum(x.TotalCredits)},
		})
	case []cxcypt.CreditRecord:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无双创学分记录")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, r := range x {
			rows = append(rows, []string{
				r.Year, r.ItemName, r.CategoryMajor, r.AwardLevel, fmtNum(r.ActualScore), r.Status,
			})
		}
		printTable(w, []string{"年份", "项目名称", "大类", "获奖等级", "学分", "状态"}, rows)
	case cxcypt.CatalogPage[cxcypt.Competition]:
		fmt.Fprintf(w, "第 %d/%d 页，共 %d 条\n", x.PageIndex, x.TotalPages, x.TotalRecords)
		rows := make([][]string, 0, len(x.Items))
		for _, it := range x.Items {
			rows = append(rows, []string{it.Code, it.Name, it.CategoryMajor, it.CategoryMinor, boolCN(it.IsEnabled)})
		}
		printTable(w, []string{"编码", "竞赛名称", "大类", "小类", "启用"}, rows)
	case cxcypt.CatalogPage[cxcypt.LibraryActivity]:
		fmt.Fprintf(w, "第 %d/%d 页，共 %d 条\n", x.PageIndex, x.TotalPages, x.TotalRecords)
		rows := make([][]string, 0, len(x.Items))
		for _, it := range x.Items {
			rows = append(rows, []string{it.Name, it.Category, it.Organizer})
		}
		printTable(w, []string{"活动名称", "类别", "举办单位"}, rows)
	case ldxt.LaborSummary:
		printKV(w, [][2]string{
			{"学号", x.StudentID},
			{"姓名", x.Name},
			{"学院", x.Department},
			{"专业", x.Major},
			{"班级", x.ClassName},
			{"年级", x.Grade},
			{"累计劳动时长", fmtNum(x.TotalHours)},
			{"劳动总学分", fmtNum(x.TotalCredits)},
		})
	case []ldxt.LaborRecord:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无劳动教育记录")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, r := range x {
			rows = append(rows, []string{
				r.Term, r.Name, r.Category, fmtNum(r.Hours), r.TimeStart, r.Status,
			})
		}
		printTable(w, []string{"学期", "活动名称", "大类", "时长", "开始时间", "状态"}, rows)
	case []ldxt.EnrollableActivity:
		if len(x) == 0 {
			fmt.Fprintln(w, "暂无可报名活动")
			return
		}
		rows := make([][]string, 0, len(x))
		for _, a := range x {
			rows = append(rows, []string{
				a.Name, a.Category, fmtNum(a.Hours), a.Location, a.TimeStart, boolCN(a.IsEnrolled),
			})
		}
		printTable(w, []string{"活动名称", "大类", "时长", "地点", "开始时间", "已报名"}, rows)
	case xkjs.Page[xkjs.Student]:
		fmt.Fprintf(w, "第 %d/%d 页，共 %d 条\n", x.PageIndex, x.PageCount, x.TotalRecords)
		rows := make([][]string, 0, len(x.Items))
		for _, s := range x.Items {
			rows = append(rows, []string{s.Account, s.Name, s.College, s.Major})
		}
		printTable(w, []string{"学号", "姓名", "学院", "专业"}, rows)
	case xkjs.Page[xkjs.Teacher]:
		fmt.Fprintf(w, "第 %d/%d 页，共 %d 条\n", x.PageIndex, x.PageCount, x.TotalRecords)
		rows := make([][]string, 0, len(x.Items))
		for _, t := range x.Items {
			rows = append(rows, []string{t.Account, t.Name, t.College})
		}
		printTable(w, []string{"工号", "姓名", "学院"}, rows)
	case []jwmobile.CurrentLesson:
		if len(x) == 0 {
			fmt.Fprintln(w, "当前无进行中的课堂")
			return
		}
		for _, l := range x {
			fmt.Fprintf(w, "%s (%s) — 活动数: %d\n", l.CourseName, l.CourseID, len(l.Activities))
			for _, a := range l.Activities {
				fmt.Fprintf(w, "  - [%s] %s (%s)\n", a.Type, a.Title, a.ActivityID)
			}
		}
	default:
		b, _ := json.MarshalIndent(stripRawFields(v), "", "  ")
		fmt.Fprintln(w, string(b))
	}
}

func printKV(w io.Writer, pairs [][2]string) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	for _, p := range pairs {
		val := strings.TrimSpace(p[1])
		if val == "" {
			val = "-"
		}
		fmt.Fprintf(tw, "%s:\t%s\n", p[0], val)
	}
	_ = tw.Flush()
}

func printTable(w io.Writer, headers []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(headers, "\t"))
	seps := make([]string, len(headers))
	for i, h := range headers {
		seps[i] = strings.Repeat("-", len([]rune(h))*2)
	}
	fmt.Fprintln(tw, strings.Join(seps, "\t"))
	for _, r := range rows {
		cleaned := make([]string, len(r))
		for i, c := range r {
			c = strings.TrimSpace(c)
			if c == "" {
				c = "-"
			}
			cleaned[i] = c
		}
		fmt.Fprintln(tw, strings.Join(cleaned, "\t"))
	}
	_ = tw.Flush()
}

func boolCN(b bool) string {
	if b {
		return "是"
	}
	return "否"
}

func fmtNum(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}

func weekdayCN(d int) string {
	names := []string{"", "周一", "周二", "周三", "周四", "周五", "周六", "周日"}
	if d >= 1 && d < len(names) {
		return names[d]
	}
	return fmt.Sprint(d)
}
