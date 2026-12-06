package jwxt

import (
	"errors"
	"fmt"
)

var (
	ErrNotLoggedIn = errors.New("jwxt: not logged in or session expired")
	ErrProtocol    = errors.New("jwxt: protocol error")
	ErrBusiness    = errors.New("jwxt: business error")
)

// BusinessError represents a non-zero EMAP business envelope response.
type BusinessError struct {
	Code any
	Msg  string
	URL  string
}

func (e *BusinessError) Error() string {
	return fmt.Sprintf("jwxt: business error code=%v msg=%q url=%s", e.Code, e.Msg, e.URL)
}

func (e *BusinessError) Unwrap() error {
	return ErrBusiness
}

// StudentInfo holds student profile information.
type StudentInfo struct {
	StudentID       string         `json:"student_id"`
	Name            string         `json:"name"`
	Gender          string         `json:"gender"`
	Department      string         `json:"department"`
	DepartmentCode  string         `json:"department_code"`
	Major           string         `json:"major"`
	MajorCode       string         `json:"major_code"`
	ClassName       string         `json:"class_name"`
	ClassCode       string         `json:"class_code"`
	GradeYear       string         `json:"grade_year"`
	EducationLevel  string         `json:"education_level"`
	LengthOfSchool  string         `json:"length_of_school"`
	Campus          string         `json:"campus"`
	StudentStatus   string         `json:"student_status"`
	Raw             map[string]any `json:"raw,omitempty"`
}

// Grade holds a single course grade record.
type Grade struct {
	Term         string         `json:"term"`
	TermDisplay  string         `json:"term_display"`
	CourseCode   string         `json:"course_code"`
	CourseName   string         `json:"course_name"`
	ClassID      string         `json:"class_id"`
	Credits      float64        `json:"credits"`
	Score        string         `json:"score"`
	ScoreDisplay string         `json:"score_display"`
	GradePoint   float64        `json:"grade_point"`
	CourseNature string         `json:"course_nature"`
	ExamType     string         `json:"exam_type"`
	IsPass       bool           `json:"is_pass"`
	IsValid      bool           `json:"is_valid"`
	Raw          map[string]any `json:"raw,omitempty"`
}

// GPAStats holds overall GPA and credit statistics.
type GPAStats struct {
	GPA             float64        `json:"gpa"`
	TotalCredits    float64        `json:"total_credits"`
	EarnedCredits   float64        `json:"earned_credits"`
	CourseCount     int            `json:"course_count"`
	FailedCount     int            `json:"failed_count"`
	Raw             map[string]any `json:"raw,omitempty"`
}

// GradeStatistics holds class/course grade summary stats.
type GradeStatistics struct {
	Scope      string         `json:"scope"`
	ClassID    string         `json:"class_id"`
	CourseCode string         `json:"course_code"`
	Term       string         `json:"term"`
	MaxScore   float64        `json:"max_score"`
	MinScore   float64        `json:"min_score"`
	AvgScore   float64        `json:"avg_score"`
	TotalCount int            `json:"total_count"`
	PassRate   string         `json:"pass_rate"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// GradeDistribution holds count and percentage for a grade level.
type GradeDistribution struct {
	Scope      string         `json:"scope"`
	LevelCode  string         `json:"level_code"`
	LevelName  string         `json:"level_name"`
	Count      int            `json:"count"`
	Percentage string         `json:"percentage"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// GradeRanking holds student ranking in a teaching class or course.
type GradeRanking struct {
	Scope      string         `json:"scope"`
	Rank       int            `json:"rank"`
	TotalCount int            `json:"total_count"`
	Score      string         `json:"score"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// Course holds a scheduled timetable entry.
type Course struct {
	CourseCode   string         `json:"course_code"`
	CourseName   string         `json:"course_name"`
	ClassID      string         `json:"class_id"`
	Teacher      string         `json:"teacher"`
	Location     string         `json:"location"`
	Campus       string         `json:"campus"`
	WeekDay      int            `json:"week_day"`
	StartPeriod  int            `json:"start_period"`
	EndPeriod    int            `json:"end_period"`
	WeeksText    string         `json:"weeks_text"`
	WeeksBitmap  string         `json:"weeks_bitmap"`
	IsExperiment bool           `json:"is_experiment"`
	Raw          map[string]any `json:"raw,omitempty"`
}

// UnscheduledCourse holds a course without fixed weekly slots.
type UnscheduledCourse struct {
	CourseCode string         `json:"course_code"`
	CourseName string         `json:"course_name"`
	Teacher    string         `json:"teacher"`
	WeeksText  string         `json:"weeks_text"`
	Credits    float64        `json:"credits"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// CourseAdjustment holds a schedule adjustment record.
type CourseAdjustment struct {
	CourseName string         `json:"course_name"`
	Teacher    string         `json:"teacher"`
	Reason     string         `json:"reason"`
	OldInfo    string         `json:"old_info"`
	NewInfo    string         `json:"new_info"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// ClassPeriod maps a period index to start/end HH:MM times.
type ClassPeriod struct {
	Period    int            `json:"period"`
	Name      string         `json:"name"`
	StartTime string         `json:"start_time"`
	EndTime   string         `json:"end_time"`
	Raw       map[string]any `json:"raw,omitempty"`
}

// TermCalendar describes term start/end dates and week count.
type TermCalendar struct {
	Term       string         `json:"term"`
	StartDate  string         `json:"start_date"`
	EndDate    string         `json:"end_date"`
	TotalWeeks int            `json:"total_weeks"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// CurrentWeek describes the current teaching week and weekday for a date.
type CurrentWeek struct {
	Term    string         `json:"term"`
	Date    string         `json:"date"`
	Week    int            `json:"week"`
	WeekDay int            `json:"week_day"`
	Raw     map[string]any `json:"raw,omitempty"`
}

// Exam holds an upcoming or past exam arrangement.
type Exam struct {
	Term       string         `json:"term"`
	CourseCode string         `json:"course_code"`
	CourseName string         `json:"course_name"`
	ExamDate   string         `json:"exam_date"`
	StartTime  string         `json:"start_time"`
	EndTime    string         `json:"end_time"`
	Location   string         `json:"location"`
	SeatNo     string         `json:"seat_no"`
	ExamType   string         `json:"exam_type"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// MakeupExamBatch describes a makeup exam registration batch.
type MakeupExamBatch struct {
	BatchID   string         `json:"batch_id"`
	BatchName string         `json:"batch_name"`
	Term      string         `json:"term"`
	StartTime string         `json:"start_time"`
	EndTime   string         `json:"end_time"`
	Raw       map[string]any `json:"raw,omitempty"`
}

// MakeupExamCourse describes an eligible or registered makeup exam course.
type MakeupExamCourse struct {
	TaskID     string         `json:"task_id"`
	ExamCode   string         `json:"exam_code"`
	CourseCode string         `json:"course_code"`
	CourseName string         `json:"course_name"`
	StatusCode string         `json:"status_code"`
	StatusName string         `json:"status_name"`
	CanSignup  bool           `json:"can_signup"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// CodeItem holds a generic dictionary code/name pair.
type CodeItem struct {
	Code string         `json:"code"`
	Name string         `json:"name"`
	Raw  map[string]any `json:"raw,omitempty"`
}

// MajorInfo holds major dictionary metadata including parent department code.
type MajorInfo struct {
	Code           string         `json:"code"`
	Name           string         `json:"name"`
	DepartmentCode string         `json:"department_code"`
	Raw            map[string]any `json:"raw,omitempty"`
}

// ClassInfo holds administrative class metadata.
type ClassInfo struct {
	ClassID        string         `json:"class_id"`
	ClassName      string         `json:"class_name"`
	GradeYear      string         `json:"grade_year"`
	DepartmentCode string         `json:"department_code"`
	MajorCode      string         `json:"major_code"`
	Raw            map[string]any `json:"raw,omitempty"`
}

// ClassroomInfo holds classroom metadata.
type ClassroomInfo struct {
	RoomID       string         `json:"room_id"`
	RoomName     string         `json:"room_name"`
	CampusCode   string         `json:"campus_code"`
	BuildingCode string         `json:"building_code"`
	Capacity     int            `json:"capacity"`
	Raw          map[string]any `json:"raw,omitempty"`
}

// TrainingPlan holds personal training plan metadata and course rows.
type TrainingPlan struct {
	PlanID   string           `json:"plan_id"`
	PlanName string           `json:"plan_name"`
	Courses  []map[string]any `json:"courses"`
	Raw      map[string]any   `json:"raw,omitempty"`
}

// AcademicCompletion holds graduation audit summary.
type AcademicCompletion struct {
	PlanID            string         `json:"plan_id"`
	StudentID         string         `json:"student_id"`
	RequiredCredits   float64        `json:"required_credits"`
	EarnedCredits     float64        `json:"earned_credits"`
	RemainingCredits  float64        `json:"remaining_credits"`
	CompletionRate    string         `json:"completion_rate"`
	Status            string         `json:"status"`
	LastCalculatedAt  string         `json:"last_calculated_at"`
	Raw               map[string]any `json:"raw,omitempty"`
}

// AcademicCompletionGroup holds per-course-group audit breakdown.
type AcademicCompletionGroup struct {
	GroupCode       string         `json:"group_code"`
	GroupName       string         `json:"group_name"`
	Category        string         `json:"category"`
	RequiredCredits float64        `json:"required_credits"`
	EarnedCredits   float64        `json:"earned_credits"`
	Description     string         `json:"description"`
	Passed          bool           `json:"passed"`
	Raw             map[string]any `json:"raw,omitempty"`
}

// AcademicWarning holds an academic warning evaluation result.
type AcademicWarning struct {
	Term        string         `json:"term"`
	Level       string         `json:"level"`
	Reason      string         `json:"reason"`
	Status      string         `json:"status"`
	Raw         map[string]any `json:"raw,omitempty"`
}

// EvaluationType describes a teaching evaluation category.
type EvaluationType struct {
	Code         string         `json:"code"`
	Name         string         `json:"name"`
	PendingCount int            `json:"pending_count"`
	Raw          map[string]any `json:"raw,omitempty"`
}

// EvaluationTask describes a pending or completed questionnaire task.
type EvaluationTask struct {
	TaskID      string         `json:"task_id"`
	CourseCode  string         `json:"course_code"`
	CourseName  string         `json:"course_name"`
	TeacherName string         `json:"teacher_name"`
	TeacherID   string         `json:"teacher_id"`
	EvalType    string         `json:"eval_type"`
	Completed   bool           `json:"completed"`
	Raw         map[string]any `json:"raw,omitempty"`
}

// EvaluationQuestion describes one question in an evaluation questionnaire.
type EvaluationQuestion struct {
	ID      string           `json:"id"`
	Title   string           `json:"title"`
	Type    string           `json:"type"`
	Options []map[string]any `json:"options,omitempty"`
	Raw     map[string]any   `json:"raw,omitempty"`
}

// EvaluationDetail holds questions for an evaluation task.
type EvaluationDetail struct {
	TaskID    string               `json:"task_id"`
	Questions []EvaluationQuestion `json:"questions"`
	Raw       map[string]any       `json:"raw,omitempty"`
}

// EvaluationAnswer carries one answer item for score calculation/submission.
type EvaluationAnswer struct {
	QuestionID string `json:"question_id"`
	OptionID   string `json:"option_id,omitempty"`
	Score      string `json:"score,omitempty"`
	Text       string `json:"text,omitempty"`
}
