package jwxt

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
)

// Client is the YSU educational administration (EMAP) client.
type Client struct {
	cas  *cas.Client
	http *httpx.Client

	authMu   sync.Mutex
	weuMu    sync.RWMutex
	weuStore map[string]string
}

// NewClient constructs a JWXTClient backed by casClient.
func NewClient(casClient *cas.Client) *Client {
	ua := ""
	if casClient != nil && casClient.HTTPClient() != nil {
		ua = casClient.HTTPClient().UserAgent
	}
	return &Client{
		cas:      casClient,
		http:     httpx.NewClient(httpx.WithUserAgent(ua)),
		weuStore: make(map[string]string),
	}
}

// HTTPClient returns the underlying httpx.Client.
func (c *Client) HTTPClient() *httpx.Client {
	return c.http
}

func buildAPIURL(path string) string {
	if strings.HasPrefix(path, "/") {
		return BaseURL + path
	}
	return AppBaseURL + "/" + path
}

func (c *Client) ensureAuthorized(ctx context.Context) error {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	for _, ck := range c.http.Jar.All() {
		if strings.Contains(strings.ToLower(ck.Domain), "jwxt.ysu.edu.cn") {
			return nil
		}
	}
	_, err := c.cas.Authorize(ctx, PortalURL, c.http)
	return err
}

func (c *Client) reauthorize(ctx context.Context) error {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	c.http.Jar.ClearDomain("jwxt.ysu.edu.cn")
	c.weuMu.Lock()
	c.weuStore = make(map[string]string)
	c.weuMu.Unlock()
	_, err := c.cas.Authorize(ctx, PortalURL, c.http)
	return err
}

// ensureWEU fetches and caches an isolated _WEU token per appID without mutating the shared jar's _WEU.
func (c *Client) ensureWEU(ctx context.Context, appID string) string {
	if appID == "" {
		return ""
	}
	c.weuMu.RLock()
	if val, ok := c.weuStore[appID]; ok && val != "" {
		c.weuMu.RUnlock()
		return val
	}
	c.weuMu.RUnlock()

	c.weuMu.Lock()
	defer c.weuMu.Unlock()
	if val, ok := c.weuStore[appID]; ok && val != "" {
		return val
	}

	temp := httpx.NewClient(httpx.WithUserAgent(c.http.UserAgent), httpx.WithMinDelay(0))
	temp.NoRedirect.Transport = c.http.NoRedirect.Transport
	for _, ck := range c.http.Jar.All() {
		if ck.Name != "_WEU" {
			temp.Jar.Install([]httpx.CookieEntry{ck})
		}
	}

	u := fmt.Sprintf("%s?id=%s", AppShowURL, url.QueryEscape(appID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err == nil {
		if resp, err := temp.DoNoRedirect(req); err == nil {
			_, _ = httpx.ReadBody(resp)
		}
	}

	for _, ck := range temp.Jar.All() {
		if ck.Name == "_WEU" && ck.Value != "" {
			c.weuStore[appID] = ck.Value
			return ck.Value
		}
	}
	return ""
}

func (c *Client) rawPost(ctx context.Context, appID, path string, form url.Values, referer string) (map[string]any, error) {
	if err := c.ensureAuthorized(ctx); err != nil {
		return nil, err
	}
	weu := c.ensureWEU(ctx, appID)
	targetURL := buildAPIURL(path)
	if form == nil {
		form = url.Values{}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if weu != "" {
		req.AddCookie(&http.Cookie{Name: "_WEU", Value: weu})
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request failed for %s: %v", ErrProtocol, targetURL, err)
	}
	bodyBytes, err := httpx.ReadBody(resp)
	if err != nil {
		return nil, fmt.Errorf("%w: read body from %s: %v", ErrProtocol, targetURL, err)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrNotLoggedIn
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%w: HTTP %d from %s", ErrProtocol, resp.StatusCode, targetURL)
	}

	bodyStr := string(bodyBytes)
	ct := resp.Header.Get("Content-Type")
	if strings.Contains(ct, "text/html") && strings.Contains(bodyStr, "authserver/login") {
		return nil, ErrNotLoggedIn
	}

	var envelope map[string]any
	if err := json.Unmarshal(bodyBytes, &envelope); err != nil {
		return nil, fmt.Errorf("%w: non-JSON response from %s", ErrProtocol, targetURL)
	}

	code := envelope["code"]
	codeStr := fmt.Sprint(code)
	if codeStr != "0" {
		msg, _ := envelope["msg"].(string)
		return nil, &BusinessError{Code: code, Msg: msg, URL: targetURL}
	}

	datas, ok := envelope["datas"].(map[string]any)
	if !ok {
		return map[string]any{}, nil
	}
	return datas, nil
}

func (c *Client) post(ctx context.Context, appID, path string, form url.Values, referer string) (map[string]any, error) {
	datas, err := c.rawPost(ctx, appID, path, form, referer)
	if err == ErrNotLoggedIn {
		if rerr := c.reauthorize(ctx); rerr != nil {
			return nil, rerr
		}
		return c.rawPost(ctx, appID, path, form, referer)
	}
	return datas, err
}

func extractRows(datas map[string]any, key string) []map[string]any {
	node, ok := datas[key]
	if !ok {
		return nil
	}
	switch v := node.(type) {
	case map[string]any:
		rawRows, _ := v["rows"].([]any)
		return toRecordSlice(rawRows)
	case []any:
		return toRecordSlice(v)
	default:
		return nil
	}
}

func toRecordSlice(items []any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func strVal(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func floatVal(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch n := v.(type) {
			case float64:
				return n
			case int:
				return float64(n)
			case string:
				if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
					return f
				}
			}
		}
	}
	return 0
}

func intVal(m map[string]any, keys ...string) int {
	return int(floatVal(m, keys...))
}

func boolVal(m map[string]any, key string) bool {
	s := strVal(m, key)
	return s == "1" || s == "是" || strings.EqualFold(s, "true")
}

func (c *Client) getCurrentTerm(ctx context.Context) (string, error) {
	datas, err := c.post(ctx, AppIDs["studentWdksapApp"], APIPaths["wdksap_dqxnxq"], nil, "")
	if err != nil {
		return "", err
	}
	rows := extractRows(datas, "dqxnxq")
	if len(rows) == 0 {
		return "", fmt.Errorf("%w: current term query returned empty", ErrProtocol)
	}
	term := strVal(rows[0], "DM")
	if term == "" {
		return "", fmt.Errorf("%w: current term DM empty", ErrProtocol)
	}
	return term, nil
}

// QueryStudentInfo fetches the logged-in student's basic profile.
func (c *Client) QueryStudentInfo(ctx context.Context) (StudentInfo, error) {
	datas, err := c.post(ctx, AppIDs["xsjbxxgl"], APIPaths["xsjbxx"], nil, "")
	if err != nil {
		return StudentInfo{}, err
	}
	rows := extractRows(datas, "cxxsjbxxlb")
	if len(rows) == 0 {
		return StudentInfo{}, fmt.Errorf("%w: student info returned empty", ErrProtocol)
	}
	r := rows[0]
	return StudentInfo{
		StudentID:      strVal(r, "XH"),
		Name:           strVal(r, "XM"),
		Gender:         strVal(r, "XBDM_DISPLAY", "XBDM"),
		Department:     strVal(r, "YXDM_DISPLAY", "DWDM_DISPLAY"),
		DepartmentCode: strVal(r, "YXDM", "DWDM"),
		Major:          strVal(r, "ZYDM_DISPLAY"),
		MajorCode:      strVal(r, "ZYDM"),
		ClassName:      strVal(r, "BJDM_DISPLAY", "BJMC"),
		ClassCode:      strVal(r, "BJDM"),
		GradeYear:      strVal(r, "XZNJ", "NJ"),
		EducationLevel: strVal(r, "PYCCDM_DISPLAY"),
		LengthOfSchool: strVal(r, "XZ"),
		Campus:         strVal(r, "XXXQDM_DISPLAY"),
		StudentStatus:  strVal(r, "XJZT_DISPLAY", "XJZTDM_DISPLAY"),
		Raw:            r,
	}, nil
}

// QueryGrades fetches student course grades. Passing empty term queries all terms.
func (c *Client) QueryGrades(ctx context.Context, term, courseName string) ([]Grade, error) {
	var query []map[string]any
	if term != "" {
		query = append(query, map[string]any{"name": "XNXQDM", "value": term, "linkOpt": "and", "builder": "m_value_equal"})
	}
	if courseName != "" {
		query = append(query, map[string]any{"name": "XSKCM", "value": courseName, "linkOpt": "and", "builder": "include"})
	}
	query = append(query,
		map[string]any{"name": "SFYX", "caption": "是否有效", "linkOpt": "AND", "builderList": "cbl_m_List", "builder": "m_value_equal", "value": "1", "value_display": "是"},
		map[string]any{"name": "SHOWMAXCJ", "caption": "显示最高成绩", "linkOpt": "AND", "builderList": "cbl_String", "builder": "equal", "value": 0, "value_display": "否"},
		map[string]any{"name": "BY1", "caption": "备用1", "linkOpt": "AND", "builderList": "cbl_m_List", "builder": "equal", "value": "1"},
	)
	qBytes, _ := json.Marshal(query)
	form := url.Values{
		"querySetting": {string(qBytes)},
		"pageSize":     {"200"},
		"pageNumber":   {"1"},
		"*order":       {"-XNXQDM,-KCH"},
	}
	datas, err := c.post(ctx, AppIDs["cjcx"], APIPaths["cjcx"], form, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "xscjcx")
	out := make([]Grade, 0, len(rows))
	for _, r := range rows {
		score := strVal(r, "ZCJ", "XSZCJMC")
		out = append(out, Grade{
			Term:         strVal(r, "XNXQDM"),
			TermDisplay:  strVal(r, "XNXQDM_DISPLAY"),
			CourseCode:   strVal(r, "XSKCH", "KCH"),
			CourseName:   strVal(r, "XSKCM", "KCM"),
			ClassID:      strVal(r, "JXBID"),
			Credits:      floatVal(r, "XF"),
			Score:        score,
			ScoreDisplay: strVal(r, "XSZCJMC", "ZCJ"),
			GradePoint:   floatVal(r, "XFJD"),
			CourseNature: strVal(r, "KCXZDM_DISPLAY", "KCXZDM"),
			ExamType:     strVal(r, "KSLXDM_DISPLAY", "KSLXDM"),
			IsPass:       boolVal(r, "SFJG"),
			IsValid:      boolVal(r, "SFYX"),
			Raw:          r,
		})
	}
	return out, nil
}

// QueryGPAStats fetches overall GPA and credit statistics.
func (c *Client) QueryGPAStats(ctx context.Context) (GPAStats, error) {
	datas, err := c.post(ctx, AppIDs["cjcx"], APIPaths["cjcx_gpa"], nil, "")
	if err != nil {
		return GPAStats{}, err
	}
	rows := extractRows(datas, "cxzxfaxfjd")
	if len(rows) == 0 {
		return GPAStats{}, nil
	}
	r := rows[0]
	return GPAStats{
		GPA:           floatVal(r, "PPJDZG", "PPJDCX"),
		TotalCredits:  floatVal(r, "BXKHDXF") + floatVal(r, "XXKHDXF"),
		EarnedCredits: floatVal(r, "XWKHDXF", "BXKHDXF"),
		CourseCount:   intVal(r, "MS"),
		FailedCount:   intVal(r, "BJGMS"),
		Raw:           r,
	}, nil
}

func buildGradeStatsRequest(term, classID, courseCode string) (url.Values, error) {
	if (classID == "") == (courseCode == "") {
		return nil, fmt.Errorf("jwxt: specify exactly one of classID or courseCode")
	}
	tjlx := "01"
	jxbid := classID
	if courseCode != "" {
		tjlx = "02"
		jxbid = "*"
	}
	return url.Values{
		"XNXQDM": {term},
		"JXBID":  {jxbid},
		"KCH":    {courseCode},
		"TJLX":   {tjlx},
	}, nil
}

// QueryGradeStatistics queries high/low/avg scores for a teaching class or course.
func (c *Client) QueryGradeStatistics(ctx context.Context, term, classID, courseCode string) ([]GradeStatistics, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	form, err := buildGradeStatsRequest(term, classID, courseCode)
	if err != nil {
		return nil, err
	}
	datas, err := c.post(ctx, AppIDs["cjcx"], APIPaths["jxbcjtjcx"], form, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "jxbcjtjcx")
	out := make([]GradeStatistics, 0, len(rows))
	for _, r := range rows {
		scope := "class"
		if strVal(r, "TJLX") == "02" {
			scope = "course"
		}
		out = append(out, GradeStatistics{
			Scope:      scope,
			ClassID:    strVal(r, "JXBID"),
			CourseCode: strVal(r, "KCH"),
			Term:       strVal(r, "XNXQDM"),
			MaxScore:   floatVal(r, "ZGF"),
			MinScore:   floatVal(r, "ZDF"),
			AvgScore:   floatVal(r, "PJF"),
			TotalCount: intVal(r, "ZRS"),
			PassRate:   strVal(r, "JGL"),
			Raw:        r,
		})
	}
	return out, nil
}

// QueryGradeDistribution queries grade level count distribution.
func (c *Client) QueryGradeDistribution(ctx context.Context, term, classID, courseCode string) ([]GradeDistribution, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	form, err := buildGradeStatsRequest(term, classID, courseCode)
	if err != nil {
		return nil, err
	}
	datas, err := c.post(ctx, AppIDs["cjcx"], APIPaths["jxbcjfbcx"], form, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "jxbcjfbcx")
	out := make([]GradeDistribution, 0, len(rows))
	for _, r := range rows {
		scope := "class"
		if strVal(r, "TJLX") == "02" {
			scope = "course"
		}
		out = append(out, GradeDistribution{
			Scope:      scope,
			LevelCode:  strVal(r, "DJDM"),
			LevelName:  strVal(r, "DJDM_DISPLAY"),
			Count:      intVal(r, "DJSL"),
			Percentage: strVal(r, "BL"),
			Raw:        r,
		})
	}
	return out, nil
}

// QueryGradeRanking queries student ranking within a teaching class or whole course.
func (c *Client) QueryGradeRanking(ctx context.Context, term, classID, courseCode, studentID string) ([]GradeRanking, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	if studentID == "" {
		info, err := c.QueryStudentInfo(ctx)
		if err != nil {
			return nil, err
		}
		studentID = info.StudentID
	}
	form, err := buildGradeStatsRequest(term, classID, courseCode)
	if err != nil {
		return nil, err
	}
	form.Set("XH", studentID)
	datas, err := c.post(ctx, AppIDs["cjcx"], APIPaths["jxbxspmcx"], form, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "jxbxspmcx")
	out := make([]GradeRanking, 0, len(rows))
	for _, r := range rows {
		scope := "class"
		if strVal(r, "TJLX") == "02" {
			scope = "course"
		}
		out = append(out, GradeRanking{
			Scope:      scope,
			Rank:       intVal(r, "PM"),
			TotalCount: intVal(r, "ZRS"),
			Score:      strVal(r, "PMF"),
			Raw:        r,
		})
	}
	return out, nil
}

func parseCourses(rows []map[string]any, isExperiment bool) []Course {
	out := make([]Course, 0, len(rows))
	for _, r := range rows {
		out = append(out, Course{
			CourseCode:   strVal(r, "KCH"),
			CourseName:   strVal(r, "KCM"),
			ClassID:      strVal(r, "JXBID"),
			Teacher:      strVal(r, "SKJS", "JSMC"),
			Location:     strVal(r, "JASMC"),
			Campus:       strVal(r, "XXXQDM_DISPLAY", "XQMC"),
			WeekDay:      intVal(r, "SKXQ", "XQ"),
			StartPeriod:  intVal(r, "KSJC"),
			EndPeriod:    intVal(r, "JSJC"),
			WeeksText:    strVal(r, "ZCMC"),
			WeeksBitmap:  strVal(r, "SKZC"),
			IsExperiment: isExperiment,
			Raw:          r,
		})
	}
	return out
}

// QuerySchedule fetches the student's theory timetable (optionally merging experimental courses).
func (c *Client) QuerySchedule(ctx context.Context, term string, includeExperiment bool) ([]Course, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	form := url.Values{"XNXQDM": {term}}
	datas, err := c.post(ctx, AppIDs["wdkb"], APIPaths["wdkb"], form, "")
	if err != nil {
		return nil, err
	}
	courses := parseCourses(extractRows(datas, "cxxszhxqkb"), false)
	if includeExperiment {
		if exp, err := c.QueryScheduleExperimental(ctx, term, ""); err == nil {
			courses = append(courses, exp...)
		}
	}
	return courses, nil
}

// QueryScheduleExperimental fetches experimental courses from the syxkjg module.
func (c *Client) QueryScheduleExperimental(ctx context.Context, term, studentID string) ([]Course, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	if studentID == "" {
		info, err := c.QueryStudentInfo(ctx)
		if err != nil {
			return nil, err
		}
		studentID = info.StudentID
	}
	form := url.Values{"XNXQDM": {term}, "XH": {studentID}, "KBLB": {"2"}}
	datas, err := c.post(ctx, AppIDs["wdkb_sy"], APIPaths["wdkb_sy"], form, "")
	if err != nil {
		return nil, err
	}
	return parseCourses(extractRows(datas, "cxxskb"), true), nil
}

// QueryUnscheduledCourses fetches unscheduled courses for term.
func (c *Client) QueryUnscheduledCourses(ctx context.Context, term string) ([]UnscheduledCourse, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	datas, err := c.post(ctx, AppIDs["wdkb"], APIPaths["wdkb_wpkc"], url.Values{"XNXQDM": {term}}, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "xswpkc")
	out := make([]UnscheduledCourse, 0, len(rows))
	for _, r := range rows {
		out = append(out, UnscheduledCourse{
			CourseCode: strVal(r, "KCH"),
			CourseName: strVal(r, "KCM"),
			Teacher:    strVal(r, "SKJS"),
			WeeksText:  strVal(r, "SKZC"),
			Credits:    floatVal(r, "XF"),
			Raw:        r,
		})
	}
	return out, nil
}

// QueryClassPeriods fetches period start/end times.
func (c *Client) QueryClassPeriods(ctx context.Context) ([]ClassPeriod, error) {
	datas, err := c.post(ctx, AppIDs["wdkb"], APIPaths["jc"], nil, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "jc")
	out := make([]ClassPeriod, 0, len(rows))
	for _, r := range rows {
		out = append(out, ClassPeriod{
			Period:    intVal(r, "DM"),
			Name:      strVal(r, "MC"),
			StartTime: strVal(r, "KSSJ"),
			EndTime:   strVal(r, "JSSJ"),
			Raw:       r,
		})
	}
	return out, nil
}

// QueryTermCalendar fetches term start/end dates and week count.
func (c *Client) QueryTermCalendar(ctx context.Context, term string) (TermCalendar, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return TermCalendar{}, err
		}
	}
	datas, err := c.post(ctx, AppIDs["wdkb"], APIPaths["cxxljc"], url.Values{"XNXQDM": {term}}, "")
	if err != nil {
		return TermCalendar{}, err
	}
	rows := extractRows(datas, "cxxljc")
	if len(rows) == 0 {
		return TermCalendar{Term: term}, nil
	}
	r := rows[0]
	return TermCalendar{
		Term:       term,
		StartDate:  strVal(r, "KSRQ", "XQKSRQ"),
		EndDate:    strVal(r, "JSRQ", "XQJSRQ"),
		TotalWeeks: intVal(r, "ZZS", "ZCS"),
		Raw:        r,
	}, nil
}

// QueryCurrentWeek resolves teaching week and weekday for dateStr (YYYY-MM-DD, defaults to today).
func (c *Client) QueryCurrentWeek(ctx context.Context, dateStr string) (CurrentWeek, error) {
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}
	datas, err := c.post(ctx, AppIDs["wdkb"], APIPaths["dqzc"], url.Values{"RQ": {dateStr}}, "")
	if err != nil {
		return CurrentWeek{}, err
	}
	rows := extractRows(datas, "dqzc")
	if len(rows) == 0 {
		return CurrentWeek{Date: dateStr}, nil
	}
	r := rows[0]
	return CurrentWeek{
		Term:    strVal(r, "XNXQDM"),
		Date:    dateStr,
		Week:    intVal(r, "ZC"),
		WeekDay: intVal(r, "XQ"),
		Raw:     r,
	}, nil
}

// QueryCoursesOnDate returns courses scheduled on dateStr (YYYY-MM-DD, defaults to today).
func (c *Client) QueryCoursesOnDate(ctx context.Context, dateStr string, includeExperiment bool) ([]Course, error) {
	cw, err := c.QueryCurrentWeek(ctx, dateStr)
	if err != nil {
		return nil, err
	}
	all, err := c.QuerySchedule(ctx, cw.Term, includeExperiment)
	if err != nil {
		return nil, err
	}
	out := make([]Course, 0)
	for _, course := range all {
		if course.WeekDay != cw.WeekDay {
			continue
		}
		if cw.Week > 0 && len(course.WeeksBitmap) >= cw.Week {
			if course.WeeksBitmap[cw.Week-1] != '1' {
				continue
			}
		}
		out = append(out, course)
	}
	return out, nil
}

// QueryExams fetches exam arrangements for term.
func (c *Client) QueryExams(ctx context.Context, term string) ([]Exam, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	paramBytes, _ := json.Marshal(map[string]string{"XNXQDM": term})
	datas, err := c.post(ctx, AppIDs["studentWdksapApp"], APIPaths["wdksap"], url.Values{"requestParamStr": {string(paramBytes)}}, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "cxxsksap")
	out := make([]Exam, 0, len(rows))
	for _, r := range rows {
		out = append(out, Exam{
			Term:       strVal(r, "XNXQDM"),
			CourseCode: strVal(r, "KCH"),
			CourseName: strVal(r, "KCM"),
			ExamDate:   strVal(r, "KSRQ", "KSSJ"),
			StartTime:  strVal(r, "KSSJ"),
			EndTime:    strVal(r, "JSSJ"),
			Location:   strVal(r, "JASMC", "KSDD"),
			SeatNo:     strVal(r, "ZWH"),
			ExamType:   strVal(r, "KSLXDM_DISPLAY", "KSLXMC"),
			Raw:        r,
		})
	}
	return out, nil
}

// QueryMakeupExamBatches fetches makeup exam batches.
func (c *Client) QueryMakeupExamBatches(ctx context.Context, term string) ([]MakeupExamBatch, error) {
	if term == "" {
		datas, err := c.post(ctx, AppIDs["bkbl"], APIPaths["bkxtcs"], url.Values{"CSDM": {"KW"}, "ZCSDM": {"BKBMXNXQ"}}, "")
		if err == nil {
			if rows := extractRows(datas, "cxxtcs"); len(rows) > 0 {
				term = strVal(rows[0], "CSZA")
			}
		}
		if term == "" {
			var err error
			if term, err = c.getCurrentTerm(ctx); err != nil {
				return nil, err
			}
		}
	}
	datas, err := c.post(ctx, AppIDs["bkbl"], APIPaths["bkkspc"], url.Values{"XNXQDM": {term}}, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "cxbkkspc")
	out := make([]MakeupExamBatch, 0, len(rows))
	for _, r := range rows {
		out = append(out, MakeupExamBatch{
			BatchID:   strVal(r, "KSDM"),
			BatchName: strVal(r, "KSMC"),
			Term:      strVal(r, "XNXQDM"),
			StartTime: strVal(r, "BMKSSJ"),
			EndTime:   strVal(r, "BMJSSJ"),
			Raw:       r,
		})
	}
	return out, nil
}

// QueryMakeupExamCourses fetches eligible or registered makeup exam courses.
func (c *Client) QueryMakeupExamCourses(ctx context.Context, batchID string, registered bool) ([]MakeupExamCourse, error) {
	query := []map[string]any{
		{"name": "KSDM", "value": batchID, "linkOpt": "and", "builder": "m_value_equal"},
	}
	if registered {
		query = append(query, map[string]any{"name": "KSBMZTDM", "value": "02", "linkOpt": "and", "builder": "m_value_equal"})
	} else {
		query = append(query,
			map[string]any{"name": "SFKBM", "value": "1", "linkOpt": "and", "builder": "m_value_equal"},
			map[string]any{"name": "KSBMZTDM", "value": "02", "linkOpt": "and", "builder": "notEqual"},
		)
	}
	qBytes, _ := json.Marshal(query)
	datas, err := c.post(ctx, AppIDs["bkbl"], APIPaths["bkbmmx"], url.Values{"querySetting": {string(qBytes)}}, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "cxbkbmmx")
	out := make([]MakeupExamCourse, 0, len(rows))
	for _, r := range rows {
		out = append(out, MakeupExamCourse{
			TaskID:     strVal(r, "KSRWID"),
			ExamCode:   strVal(r, "KSDM"),
			CourseCode: strVal(r, "KCH"),
			CourseName: strVal(r, "KCM"),
			StatusCode: strVal(r, "KSBMZTDM"),
			StatusName: strVal(r, "KSBMZTDM_DISPLAY"),
			CanSignup:  boolVal(r, "SFKBM"),
			Raw:        r,
		})
	}
	return out, nil
}

// SignupMakeupExam submits a makeup exam registration request.
func (c *Client) SignupMakeupExam(ctx context.Context, studentID, taskID, examCode string) error {
	if studentID == "" {
		info, err := c.QueryStudentInfo(ctx)
		if err != nil {
			return err
		}
		studentID = info.StudentID
	}
	paramBytes, _ := json.Marshal([]map[string]string{{
		"XH":       studentID,
		"KSRWID":   taskID,
		"KSBMZTDM": "02",
		"KSDM":     examCode,
	}})
	datas, err := c.post(ctx, AppIDs["bkbl"], APIPaths["xgksrwxs"], url.Values{"param": {string(paramBytes)}}, "")
	if err != nil {
		return err
	}
	node, _ := datas["xgksrwxs"].(map[string]any)
	ext, _ := node["extParams"].(map[string]any)
	if strVal(ext, "code") != "1" {
		return &BusinessError{Code: strVal(ext, "code"), Msg: strVal(ext, "msg"), URL: buildAPIURL(APIPaths["xgksrwxs"])}
	}
	return nil
}

func (c *Client) queryCodeTable(ctx context.Context, pathKey string) ([]CodeItem, error) {
	datas, err := c.post(ctx, AppIDs["kcbcx"], APIPaths[pathKey], nil, KcbcxIndexURL)
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "code")
	out := make([]CodeItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, CodeItem{
			Code: strVal(r, "id"),
			Name: strVal(r, "name"),
			Raw:  r,
		})
	}
	return out, nil
}

// QueryGradeYears lists grade years from the kcbcx dictionary.
func (c *Client) QueryGradeYears(ctx context.Context) ([]CodeItem, error) {
	return c.queryCodeTable(ctx, "code_nj")
}

// QueryDepartments lists departments/colleges.
func (c *Client) QueryDepartments(ctx context.Context) ([]CodeItem, error) {
	return c.queryCodeTable(ctx, "code_yxdm")
}

// QueryMajors lists majors, optionally filtered by department code.
func (c *Client) QueryMajors(ctx context.Context, departmentCode string) ([]MajorInfo, error) {
	items, err := c.queryCodeTable(ctx, "code_zydm")
	if err != nil {
		return nil, err
	}
	out := make([]MajorInfo, 0, len(items))
	for _, it := range items {
		other, _ := it.Raw["otherFields"].(map[string]any)
		dept := strVal(other, "YXDM")
		if departmentCode != "" && dept != departmentCode {
			continue
		}
		out = append(out, MajorInfo{
			Code:           it.Code,
			Name:           it.Name,
			DepartmentCode: dept,
			Raw:            it.Raw,
		})
	}
	return out, nil
}

// QueryClassList lists administrative classes matching optional filters.
func (c *Client) QueryClassList(ctx context.Context, gradeYear, departmentCode, majorCode string) ([]ClassInfo, error) {
	form := url.Values{"SFYPK": {"1"}}
	if gradeYear != "" {
		form.Set("NJ", gradeYear)
	}
	if departmentCode != "" {
		form.Set("YXDM", departmentCode)
	}
	if majorCode != "" {
		form.Set("ZYDM", majorCode)
	}
	datas, err := c.post(ctx, AppIDs["kcbcx"], APIPaths["bjcx"], form, KcbcxIndexURL)
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "bjcx")
	out := make([]ClassInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, ClassInfo{
			ClassID:        strVal(r, "BJDM"),
			ClassName:      strVal(r, "BJMC"),
			GradeYear:      strVal(r, "NJ"),
			DepartmentCode: strVal(r, "YXDM"),
			MajorCode:      strVal(r, "ZYDM"),
			Raw:            r,
		})
	}
	return out, nil
}

// QueryClassSchedule fetches timetable for a specific classID.
func (c *Client) QueryClassSchedule(ctx context.Context, classID, term string) ([]Course, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	paramBytes, _ := json.Marshal(map[string]string{"XNXQDM": term, "BJDM": classID})
	datas, err := c.post(ctx, AppIDs["kcbcx"], APIPaths["kcbcx"], url.Values{"requestParamStr": {string(paramBytes)}}, KcbcxIndexURL)
	if err != nil {
		return nil, err
	}
	return parseCourses(extractRows(datas, "querybjkb"), false), nil
}

// QueryCampuses lists campuses.
func (c *Client) QueryCampuses(ctx context.Context) ([]CodeItem, error) {
	return c.queryCodeTable(ctx, "code_xxxq")
}

// QueryTeachingBuildings lists teaching buildings, optionally filtered by campus code.
func (c *Client) QueryTeachingBuildings(ctx context.Context, campusCode string) ([]CodeItem, error) {
	items, err := c.queryCodeTable(ctx, "code_jxldm")
	if err != nil {
		return nil, err
	}
	if campusCode == "" {
		return items, nil
	}
	out := make([]CodeItem, 0, len(items))
	for _, it := range items {
		other, _ := it.Raw["otherFields"].(map[string]any)
		if strVal(other, "XXXQDM") == campusCode {
			out = append(out, it)
		}
	}
	return out, nil
}

// QueryClassrooms lists classrooms matching optional filters.
func (c *Client) QueryClassrooms(ctx context.Context, term, campusCode, buildingCode, roomName string) ([]ClassroomInfo, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	var query []map[string]any
	if campusCode != "" {
		query = append(query, map[string]any{"name": "XXXQDM", "value": campusCode, "linkOpt": "and", "builder": "equal"})
	}
	if buildingCode != "" {
		query = append(query, map[string]any{"name": "JXLDM", "value": buildingCode, "linkOpt": "and", "builder": "equal"})
	}
	if roomName != "" {
		query = append(query, map[string]any{"name": "JASMC", "value": roomName, "linkOpt": "and", "builder": "include"})
	}
	qBytes, _ := json.Marshal(query)
	form := url.Values{
		"XNXQDM":       {term},
		"querySetting": {string(qBytes)},
		"pageSize":     {"200"},
		"pageNumber":   {"1"},
	}
	datas, err := c.post(ctx, AppIDs["kcbcx"], APIPaths["jscx"], form, KcbcxIndexURL)
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "jscx")
	out := make([]ClassroomInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, ClassroomInfo{
			RoomID:       strVal(r, "JASDM"),
			RoomName:     strVal(r, "JASMC"),
			CampusCode:   strVal(r, "XXXQDM"),
			BuildingCode: strVal(r, "JXLDM"),
			Capacity:     intVal(r, "SKZWS", "ZWS"),
			Raw:          r,
		})
	}
	return out, nil
}

// QueryClassroomSchedule fetches timetable for a specific roomID.
func (c *Client) QueryClassroomSchedule(ctx context.Context, roomID, term string) ([]Course, error) {
	if term == "" {
		var err error
		if term, err = c.getCurrentTerm(ctx); err != nil {
			return nil, err
		}
	}
	paramBytes, _ := json.Marshal(map[string]string{"XNXQDM": term, "JASDM": roomID})
	datas, err := c.post(ctx, AppIDs["kcbcx"], APIPaths["jaskb"], url.Values{"requestParamStr": {string(paramBytes)}}, KcbcxIndexURL)
	if err != nil {
		return nil, err
	}
	return parseCourses(extractRows(datas, "queryjaskb"), false), nil
}

// QueryTrainingPlan fetches personal training plan and its courses.
func (c *Client) QueryTrainingPlan(ctx context.Context) (TrainingPlan, error) {
	datas, err := c.post(ctx, AppIDs["xsfacx"], APIPaths["pyfa"], nil, "")
	if err != nil {
		return TrainingPlan{}, err
	}
	rows := extractRows(datas, "grpyfacx")
	if len(rows) == 0 {
		return TrainingPlan{}, nil
	}
	r := rows[0]
	planID := strVal(r, "PYFADM")
	plan := TrainingPlan{
		PlanID:   planID,
		PlanName: strVal(r, "PYFAMC"),
		Raw:      r,
	}
	if planID != "" {
		cDatas, err := c.post(ctx, AppIDs["xsfacx"], APIPaths["pyfa_courses"], url.Values{"PYFADM": {planID}, "pageSize": {"500"}, "pageNumber": {"1"}}, "")
		if err == nil {
			plan.Courses = extractRows(cDatas, "kzkccx")
		}
	}
	return plan, nil
}

func (c *Client) queryCompletionRow(ctx context.Context) (map[string]any, error) {
	datas, err := c.post(ctx, AppIDs["xywccx"], APIPaths["xywc"], url.Values{"*order": {"-CZSJ"}}, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "cxxsscfa")
	if len(rows) == 0 {
		return nil, fmt.Errorf("%w: academic completion returned empty", ErrProtocol)
	}
	return rows[0], nil
}

func parseAcademicCompletion(r map[string]any) AcademicCompletion {
	return AcademicCompletion{
		PlanID:           strVal(r, "PYFADM"),
		StudentID:        strVal(r, "XH"),
		RequiredCredits:  floatVal(r, "YQXF"),
		EarnedCredits:    floatVal(r, "WCXF"),
		RemainingCredits: floatVal(r, "QXF", "SYXF"),
		CompletionRate:   strVal(r, "WCL"),
		Status:           strVal(r, "WCZT_DISPLAY", "SFTG_DISPLAY"),
		LastCalculatedAt: strVal(r, "CZSJ"),
		Raw:              r,
	}
}

// QueryAcademicCompletion fetches graduation audit summary.
func (c *Client) QueryAcademicCompletion(ctx context.Context) (AcademicCompletion, error) {
	r, err := c.queryCompletionRow(ctx)
	if err != nil {
		return AcademicCompletion{}, err
	}
	return parseAcademicCompletion(r), nil
}

// QueryAcademicCompletionDetail fetches per-course-group completion breakdown.
func (c *Client) QueryAcademicCompletionDetail(ctx context.Context) ([]AcademicCompletionGroup, error) {
	r, err := c.queryCompletionRow(ctx)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"XH":     {strVal(r, "XH")},
		"PYFADM": {strVal(r, "PYFADM")},
		"BYNJDM": {strVal(r, "BYNJDM")},
		"SCLBDM": {strVal(r, "SCLBDM")},
	}
	datas, err := c.post(ctx, AppIDs["xywccx"], APIPaths["xywc_detail"], form, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "cxscfakz")
	out := make([]AcademicCompletionGroup, 0, len(rows))
	for _, g := range rows {
		out = append(out, AcademicCompletionGroup{
			GroupCode:       strVal(g, "KZH"),
			GroupName:       strVal(g, "KZM"),
			Category:        strVal(g, "KCXZDM_DISPLAY", "KZLXDM"),
			RequiredCredits: floatVal(g, "YQXF"),
			EarnedCredits:   floatVal(g, "WCXF"),
			Description:     strVal(g, "WCMS"),
			Passed:          boolVal(g, "SFTG"),
			Raw:             g,
		})
	}
	return out, nil
}

// RecalculateAcademicCompletion triggers server-side graduation audit recalculation and polls until done.
func (c *Client) RecalculateAcademicCompletion(ctx context.Context, pollInterval time.Duration) (AcademicCompletion, error) {
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	r, err := c.queryCompletionRow(ctx)
	if err != nil {
		return AcademicCompletion{}, err
	}
	pyfadm := strVal(r, "PYFADM")
	studentID := strVal(r, "XH")
	bynjdm := strVal(r, "BYNJDM")
	if bynjdm == "" {
		bynjdm = "-"
	}
	sclbdm := strVal(r, "SCLBDM")
	if sclbdm == "" {
		sclbdm = "04"
	}

	datas, err := c.post(ctx, AppIDs["xywccx"], APIPaths["xywc_recalc"], url.Values{
		"PYFADM": {pyfadm},
		"BYNJDM": {bynjdm},
		"SCLBDM": {sclbdm},
	}, "")
	if err != nil {
		return AcademicCompletion{}, err
	}
	byscNode, _ := datas["bysc"].(map[string]any)
	if strVal(byscNode, "code") != "0" {
		return AcademicCompletion{}, &BusinessError{Code: strVal(byscNode, "code"), Msg: strVal(byscNode, "msg"), URL: buildAPIURL(APIPaths["xywc_recalc"])}
	}

	deadline := time.Now().Add(60 * time.Second)
	progressKey := "BYSC_" + studentID
	for {
		pDatas, err := c.post(ctx, AppIDs["xywccx"], APIPaths["xywc_recalc_progress"], url.Values{"ZXJDKEY": {progressKey}}, "")
		if err != nil {
			return AcademicCompletion{}, err
		}
		if rows := extractRows(pDatas, "byscjd"); len(rows) > 0 {
			total := intVal(rows[0], "ZS")
			done := intVal(rows[0], "YWCS")
			if total > 0 && done >= total {
				break
			}
		}
		if time.Now().After(deadline) {
			return AcademicCompletion{}, fmt.Errorf("%w: timed out waiting for academic completion recalculation", ErrProtocol)
		}
		select {
		case <-ctx.Done():
			return AcademicCompletion{}, ctx.Err()
		case <-time.After(pollInterval):
		}
	}
	return c.QueryAcademicCompletion(ctx)
}

// QueryAcademicWarnings fetches academic warning records.
func (c *Client) QueryAcademicWarnings(ctx context.Context) ([]AcademicWarning, error) {
	datas, err := c.post(ctx, AppIDs["xyyj"], APIPaths["xyyj"], nil, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "cxxsyjpcjg")
	out := make([]AcademicWarning, 0, len(rows))
	for _, r := range rows {
		out = append(out, AcademicWarning{
			Term:   strVal(r, "XNXQDM"),
			Level:  strVal(r, "YJDJDM_DISPLAY", "YJDJ"),
			Reason: strVal(r, "YJYY", "SM"),
			Status: strVal(r, "CLZT_DISPLAY", "YJZT"),
			Raw:    r,
		})
	}
	return out, nil
}

// QueryEvaluationTypes fetches teaching evaluation categories.
func (c *Client) QueryEvaluationTypes(ctx context.Context, term string) ([]EvaluationType, error) {
	form := url.Values{}
	if term != "" {
		form.Set("XNXQDM", term)
	}
	datas, err := c.post(ctx, AppIDs["pjapp"], APIPaths["pjlx"], form, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "getPjlx")
	out := make([]EvaluationType, 0, len(rows))
	for _, r := range rows {
		out = append(out, EvaluationType{
			Code:         strVal(r, "PJLXDM", "DM"),
			Name:         strVal(r, "PJLXMC", "MC"),
			PendingCount: intVal(r, "DPSL"),
			Raw:          r,
		})
	}
	return out, nil
}

// QueryPendingEvaluations lists pending evaluation questionnaires.
func (c *Client) QueryPendingEvaluations(ctx context.Context, evalTypeCode string) ([]EvaluationTask, error) {
	var query []map[string]any
	if evalTypeCode != "" {
		query = append(query, map[string]any{"name": "PJLXDM", "value": evalTypeCode, "linkOpt": "and", "builder": "equal"})
	}
	qBytes, _ := json.Marshal(query)
	datas, err := c.post(ctx, AppIDs["pjapp"], APIPaths["dpwj"], url.Values{"querySetting": {string(qBytes)}}, "")
	if err != nil {
		return nil, err
	}
	rows := extractRows(datas, "getDpwj")
	out := make([]EvaluationTask, 0, len(rows))
	for _, r := range rows {
		out = append(out, EvaluationTask{
			TaskID:      strVal(r, "WJDM", "PJWJDM"),
			CourseCode:  strVal(r, "KCH"),
			CourseName:  strVal(r, "KCM"),
			TeacherName: strVal(r, "BPJR", "JSXM"),
			TeacherID:   strVal(r, "BPJRXGH", "JSH"),
			EvalType:    strVal(r, "PJLXDM"),
			Completed:   boolVal(r, "SFYP"),
			Raw:         r,
		})
	}
	return out, nil
}

// GetEvaluationDetail fetches questions for a questionnaire task.
func (c *Client) GetEvaluationDetail(ctx context.Context, taskID string) (EvaluationDetail, error) {
	datas, err := c.post(ctx, AppIDs["pjapp"], APIPaths["wjtxxx"], url.Values{"WJDM": {taskID}}, "")
	if err != nil {
		return EvaluationDetail{}, err
	}
	rows := extractRows(datas, "getWjtxxx")
	questions := make([]EvaluationQuestion, 0, len(rows))
	for _, r := range rows {
		rawOpts, _ := r["TXDA"].([]any)
		questions = append(questions, EvaluationQuestion{
			ID:      strVal(r, "TXDM"),
			Title:   strVal(r, "TXMC", "WTMC"),
			Type:    strVal(r, "TXLXDM", "WTLX"),
			Options: toRecordSlice(rawOpts),
			Raw:     r,
		})
	}
	return EvaluationDetail{
		TaskID:    taskID,
		Questions: questions,
		Raw:       datas,
	}, nil
}

func evaluationFormData(taskID, teacherID string, answers []EvaluationAnswer) url.Values {
	payload := map[string]any{
		"WJDM":    taskID,
		"BPJRXGH": teacherID,
		"answers": answers,
	}
	b, _ := json.Marshal(payload)
	return url.Values{"requestParamStr": {string(b)}}
}

// CalculateEvaluationScore validates answers and previews calculated score.
func (c *Client) CalculateEvaluationScore(ctx context.Context, taskID, teacherID string, answers []EvaluationAnswer) (map[string]any, error) {
	return c.post(ctx, AppIDs["pjapp"], APIPaths["calculate_score"], evaluationFormData(taskID, teacherID, answers), "")
}

// SubmitEvaluation commits evaluation answers.
func (c *Client) SubmitEvaluation(ctx context.Context, taskID, teacherID string, answers []EvaluationAnswer) (map[string]any, error) {
	return c.post(ctx, AppIDs["pjapp"], APIPaths["commit_answer"], evaluationFormData(taskID, teacherID, answers), "")
}
