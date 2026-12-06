package jwxt

import (
	"regexp"
	"strconv"
	"strings"
)

// GradeLetter represents YSU standardized grade letters.
type GradeLetter string

type scoreBand struct {
	min    float64
	letter GradeLetter
}

var (
	termCodeRe   = regexp.MustCompile(`^(\d{4})-\d{4}-(\d)$`)
	letterCodeRe = regexp.MustCompile(`^[A-Za-z][+-]?$`)
)

var tableBefore2022 = []scoreBand{
	{96, "A+"}, {90, "A"}, {85, "B+"}, {80, "B"}, {75, "C+"},
	{70, "C"}, {65, "D+"}, {60, "D"}, {40, "F"}, {0, "F-"},
}

var table2022To2024 = []scoreBand{
	{96, "A+"}, {90, "A"}, {86, "B+"}, {82, "B"}, {78, "B-"},
	{74, "C+"}, {70, "C"}, {65, "C-"}, {60, "D"}, {40, "F"}, {0, "F-"},
}

var tableSince2024 = []scoreBand{
	{97, "A+"}, {93, "A"}, {89, "A-"}, {85, "B+"}, {81, "B"},
	{77, "B-"}, {73, "C+"}, {69, "C"}, {65, "C-"}, {60, "D"},
	{40, "F"}, {0, "F-"},
}

// GPABands defines YSU 4.5-scale GPA bands.
var GPABands = []scoreBand{
	{4.5, "A+"}, {4.3, "A"}, {4.0, "A-"}, {3.8, "B+"}, {3.4, "B"},
	{3.0, "B-"}, {2.6, "C+"}, {2.2, "C"}, {1.8, "C-"}, {1.2, "D"}, {0.0, "F"},
}

var directGradeLetters = map[string]GradeLetter{
	"A+": "A+", "A": "A", "A-": "A-",
	"B+": "B+", "B": "B", "B-": "B-",
	"C+": "C+", "C": "C", "C-": "C-",
	"D+": "D+", "D": "D", "F": "F", "F-": "F-",
	"优秀": "A", "良好": "B", "中等": "C",
	"及格": "D", "及格以上": "D", "不及格": "F",
	"合格": "C", "通过": "C", "不合格": "F", "不通过": "F",
}

func tableForSemester(semester string) []scoreBand {
	m := termCodeRe.FindStringSubmatch(semester)
	if len(m) < 3 {
		return tableSince2024
	}
	year, _ := strconv.Atoi(m[1])
	term, _ := strconv.Atoi(m[2])
	if year >= 2024 {
		return tableSince2024
	}
	if (year == 2021 && term == 2) || year == 2022 || year == 2023 {
		return table2022To2024
	}
	return tableBefore2022
}

// LetterOfScore converts a numeric score to a period-aware YSU grade letter.
func LetterOfScore(score float64, semester string) GradeLetter {
	for _, band := range tableForSemester(semester) {
		if score >= band.min {
			return band.letter
		}
	}
	return "F-"
}

// LetterOfGradeLevel converts Chinese five/two-level grade strings or letter strings to GradeLetter.
func LetterOfGradeLevel(gradeLevel string) (GradeLetter, bool) {
	text := strings.TrimSpace(gradeLevel)
	if text == "" {
		return "", false
	}
	if letterCodeRe.MatchString(text) {
		text = strings.ToUpper(text)
	}
	l, ok := directGradeLetters[text]
	return l, ok
}

// LetterOfGPA maps a 4.5-scale GPA to a GradeLetter.
func LetterOfGPA(gpa float64) GradeLetter {
	for _, band := range GPABands {
		if gpa >= band.min {
			return band.letter
		}
	}
	return "F"
}
