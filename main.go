package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const defaultBook = "data/TIME TABLE JAN_TO MAY_2027.xlsx"

type section struct {
	Label string `json:"label"`
	Col   int    `json:"col"`
}
type mergeRange struct {
	startRow int
	endRow   int
	startCol int
	endCol   int
}
type slotLayout struct {
	headerRow int
	serialCol int
	timeCol   int
}
type event struct {
	Day           string   `json:"day"`
	Time          string   `json:"time"`
	Subject       string   `json:"subject"`
	SubjectName   string   `json:"subjectName,omitempty"`
	Room          string   `json:"room,omitempty"`
	Options       []string `json:"options,omitempty"`
	Rooms         []string `json:"rooms,omitempty"`
	SharedLecture bool     `json:"sharedLecture,omitempty"`
	ContinuedLab  bool     `json:"continuedPractical,omitempty"`
}
type schedule struct {
	Sheet   string   `json:"sheet"`
	Section string   `json:"section"`
	Times   []string `json:"times"`
	Events  []event  `json:"events"`
}

var codeLike = regexp.MustCompile(`^[0-9][A-Z0-9 ,/&-]{1,30}$`)
var courseToken = regexp.MustCompile(`(?i)[A-Z]{2,5}[0-9]{3,4}[LPT]?|\b[0-9]{3,4}[LPT]\b`)
var page = template.Must(template.New("page").Parse(indexHTML))

func main() {
	if _, err := os.Stat(defaultBook); err != nil {
		log.Fatalf("default workbook missing at %s: %v", defaultBook, err)
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { _ = page.Execute(w, nil) })
	http.HandleFunc("/api/sheets", sheetsAPI)
	http.HandleFunc("/api/sections", sectionsAPI)
	http.HandleFunc("/api/timetable", timetableAPI)
	addr := ":8080"
	log.Printf("Timetable Generator listening at http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

func openBook() (*excelize.File, error) {
	return excelize.OpenFile(defaultBook)
}

func sheetsAPI(w http.ResponseWriter, r *http.Request) {
	f, err := openBook()
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	jsonOut(w, f.GetSheetList())
}

func sectionsAPI(w http.ResponseWriter, r *http.Request) {
	f, err := openBook()
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	sheet := r.URL.Query().Get("sheet")
	rows, err := f.GetRows(sheet)
	if err != nil {
		fail(w, err)
		return
	}
	if len(rows) == 0 {
		jsonOut(w, []section{})
		return
	}
	maxCol := 0
	for _, row := range rows {
		if len(row) > maxCol {
			maxCol = len(row)
		}
	}
	tutorialRow := -1
	for r := 0; r < len(rows) && r < 10; r++ {
		for _, value := range rows[r] {
			if strings.EqualFold(strings.TrimSpace(value), "TUTORIAL") {
				tutorialRow = r
				break
			}
		}
		if tutorialRow >= 0 {
			break
		}
	}
	sections := []section{}
	for c := 5; c <= maxCol; c++ {
		if tutorialRow >= 0 && c <= len(rows[tutorialRow]) {
			label := strings.TrimSpace(rows[tutorialRow][c-1])
			if label != "" && codeLike.MatchString(strings.ToUpper(label)) {
				sections = append(sections, section{Label: label, Col: c})
				continue
			}
			continue
		}
		parts := []string{}
		for rr := 1; rr <= 10 && rr <= len(rows); rr++ {
			if c <= len(rows[rr-1]) {
				v := strings.TrimSpace(rows[rr-1][c-1])
				if v != "" && codeLike.MatchString(strings.ToUpper(v)) {
					parts = append(parts, v)
				}
			}
		}
		if len(parts) == 0 {
			continue
		}
		label := parts[len(parts)-1]
		// Use the most specific code in the header stack; repeated merged-cell columns are skipped.
		if len(label) < 3 {
			continue
		}
		sections = append(sections, section{Label: label, Col: c})
	}
	if len(sections) == 0 {
		for c := 4; c <= maxCol; c++ {
			vals := []string{}
			for rr := 1; rr <= 6 && rr <= len(rows); rr++ {
				if c <= len(rows[rr-1]) {
					v := strings.TrimSpace(rows[rr-1][c-1])
					if v != "" {
						vals = append(vals, v)
					}
				}
			}
			if len(vals) > 0 {
				sections = append(sections, section{Label: strings.Join(vals, " · "), Col: c})
			}
		}
	}
	jsonOut(w, sections)
}

func timetableAPI(w http.ResponseWriter, r *http.Request) {
	f, err := openBook()
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	sheet := r.URL.Query().Get("sheet")
	col, _ := strconv.Atoi(r.URL.Query().Get("col"))
	rows, err := f.GetRows(sheet)
	if err != nil {
		fail(w, err)
		return
	}
	mergedCells, err := worksheetMergeRanges(f, sheet)
	if err != nil {
		fail(w, err)
		return
	}
	if col < 1 {
		http.Error(w, "choose a section", 400)
		return
	}
	// The workbook stores each lesson and its room/teacher details on adjacent rows.
	// Slot columns vary by sheet, so locate the serial and time columns from their headers.
	layout, ok := findSlotLayout(rows)
	if !ok {
		http.Error(w, "could not find timetable serial and time columns", 400)
		return
	}
	dayNames := []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}
	lectureCol := findLectureColumn(rows, r.URL.Query().Get("section"))
	start := -1
	for i := layout.headerRow + 1; i < len(rows); i++ {
		row := rows[i]
		if layout.serialCol < len(row) && isOne(row[layout.serialCol]) {
			start = i
			break
		}
	}
	if start < 0 {
		http.Error(w, "could not find the first timetable period", 400)
		return
	}
	times := make([]string, 14)
	events := []event{}
	groupCols := tutorialColumns(rows, r.URL.Query().Get("section"), col, lectureCol)
	for day := 0; day < 5; day++ {
		var previousGroupLab *event
		var previousSharedLab *event
		for slot := 0; slot < 14; slot++ {
			ridx := start + day*28 + slot*2
			if ridx >= len(rows) {
				break
			}
			row := rows[ridx]
			if day == 0 && layout.timeCol < len(row) {
				times[slot] = clean(row[layout.timeCol])
			}
			rawSubject := ""
			if col <= len(row) {
				rawSubject = clean(row[col-1])
			}
			ownShared := mergedAcrossBatches(mergedCells, ridx+1, col, col, groupCols)
			lesson, hasLesson := lessonAt(rows, ridx, col, dayNames[day], times[slot], ownShared)
			variants := slotElectives(rows, ridx, groupCols)
			hasOptions := len(variants) > 1
			if hasOptions && hasLesson {
				matches := false
				for _, option := range variants {
					if baseElective(option.Code) == baseElective(lesson.Subject) {
						matches = true
						break
					}
				}
				if !matches {
					hasOptions = false
				}
			}
			groupContinuation := isLabContinuation(rawSubject)
			if hasOptions {
				if !hasLesson {
					lesson = event{Day: dayNames[day], Time: times[slot]}
					hasLesson = true
				}
				lesson.Options = make([]string, len(variants))
				lesson.Rooms = make([]string, len(variants))
				for i, option := range variants {
					lesson.Options[i], lesson.Rooms[i] = option.Code, option.Room
				}
				lesson.Subject, lesson.SubjectName, lesson.Room = lesson.Options[0], "", lesson.Rooms[0]
				if isPracticalLesson(lesson) {
					previousGroupLab = &lesson
				} else {
					previousGroupLab = nil
				}
			} else if hasLesson && isLabContinuation(rawSubject) && previousGroupLab != nil {
				lesson.Subject, lesson.SubjectName, lesson.Room = previousGroupLab.Subject, previousGroupLab.SubjectName, previousGroupLab.Room
				lesson.Options, lesson.Rooms, lesson.ContinuedLab = previousGroupLab.Options, previousGroupLab.Rooms, true
			} else if !hasLesson && groupContinuation && previousGroupLab != nil {
				lesson = *previousGroupLab
				lesson.Day, lesson.Time, lesson.SharedLecture, lesson.ContinuedLab = dayNames[day], times[slot], false, true
				lesson.Options = append([]string(nil), previousGroupLab.Options...)
				lesson.Rooms = append([]string(nil), previousGroupLab.Rooms...)
				hasLesson = true
			} else if hasLesson && isPracticalLesson(lesson) {
				previousGroupLab = &lesson
			} else {
				previousGroupLab = nil
			}
			if hasLesson {
				events = append(events, lesson)
			}
			if lectureCol > 0 && lectureCol != col && lectureCol <= len(row) && mergedAcrossBatches(mergedCells, ridx+1, lectureCol, col, groupCols) {
				sharedRaw := clean(row[lectureCol-1])
				if lesson, ok := lessonAt(rows, ridx, lectureCol, dayNames[day], times[slot], true); ok {
					if isLabContinuation(sharedRaw) && previousSharedLab != nil {
						lesson.Subject, lesson.SubjectName, lesson.Room = previousSharedLab.Subject, previousSharedLab.SubjectName, previousSharedLab.Room
						lesson.Options, lesson.Rooms = previousSharedLab.Options, previousSharedLab.Rooms
						lesson.ContinuedLab = true
					} else if isPracticalLesson(lesson) {
						previousSharedLab = &lesson
					} else {
						previousSharedLab = nil
					}
					events = append(events, lesson)
				} else {
					previousSharedLab = nil
				}
			}
		}
	}
	jsonOut(w, schedule{Sheet: sheet, Section: r.URL.Query().Get("section"), Times: times, Events: events})
}

func clean(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\n", " · ")) }
func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}
func isOne(s string) bool {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil && n == 1
}
func electiveChoices(s string) []string {
	parts := courseCodes(s)
	if len(parts) < 2 {
		return nil
	}
	return parts
}
func courseCodes(s string) []string {
	parts := []string{}
	seen := map[string]bool{}
	for _, raw := range strings.Split(s, "/") {
		part := strings.TrimSpace(raw)
		if part == "" || strings.EqualFold(part, "PAID ELECTIVE") || strings.EqualFold(part, "ELECTIVE") {
			continue
		}
		matches := courseToken.FindAllString(part, -1)
		if len(matches) == 0 {
			return nil
		}
		for _, code := range matches {
			key := strings.ToUpper(code)
			if !seen[key] {
				parts = append(parts, code)
				seen[key] = true
			}
		}
	}
	return parts
}
func baseElective(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) > 0 && strings.ContainsRune("LPT", rune(code[len(code)-1])) {
		return code[:len(code)-1]
	}
	return code
}
func tutorialColumns(rows [][]string, label string, selectedCol, lectureCol int) []int {
	tutorialRow, lectureRow := -1, -1
	for i, row := range rows {
		for _, value := range row {
			if strings.EqualFold(strings.TrimSpace(value), "TUTORIAL") {
				tutorialRow = i
			}
			if strings.EqualFold(strings.TrimSpace(value), "LECTURE") {
				lectureRow = i
			}
		}
	}
	if tutorialRow < 0 || lectureRow < 0 || lectureCol < 1 || lectureCol > len(rows[lectureRow]) {
		return []int{selectedCol}
	}
	root := strings.TrimSpace(strings.Split(rows[lectureRow][lectureCol-1], "-")[0])
	cols := []int{selectedCol}
	for c, value := range rows[tutorialRow] {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(value)), strings.ToUpper(root)) && c+1 != selectedCol {
			cols = append(cols, c+1)
		}
	}
	return cols
}
func findSlotLayout(rows [][]string) (slotLayout, bool) {
	for r, row := range rows {
		serialCol, timeCol := -1, -1
		for c, value := range row {
			header := strings.ToUpper(strings.Join(strings.Fields(value), " "))
			switch header {
			case "SR.NO", "SR NO", "SRNO":
				serialCol = c
			case "HOUR", "HOURS":
				timeCol = c
			}
		}
		if timeCol >= 0 && serialCol < 0 {
			lastRow := r + 5
			if lastRow > len(rows) {
				lastRow = len(rows)
			}
			for slotRow := r + 1; slotRow < lastRow && serialCol < 0; slotRow++ {
				for c := 0; c < timeCol && c < len(rows[slotRow]); c++ {
					if isOne(rows[slotRow][c]) {
						serialCol = c
						break
					}
				}
			}
		}
		if serialCol >= 0 && timeCol >= 0 {
			return slotLayout{headerRow: r, serialCol: serialCol, timeCol: timeCol}, true
		}
	}
	return slotLayout{}, false
}
func worksheetMergeRanges(f *excelize.File, sheet string) ([]mergeRange, error) {
	cells, err := f.GetMergeCells(sheet)
	if err != nil {
		return nil, err
	}
	ranges := make([]mergeRange, 0, len(cells))
	for _, cell := range cells {
		startCol, startRow, startErr := excelize.CellNameToCoordinates(cell.GetStartAxis())
		endCol, endRow, endErr := excelize.CellNameToCoordinates(cell.GetEndAxis())
		if startErr != nil || endErr != nil {
			continue
		}
		ranges = append(ranges, mergeRange{startRow: startRow, endRow: endRow, startCol: startCol, endCol: endCol})
	}
	return ranges, nil
}
func mergedAcrossBatches(ranges []mergeRange, row, sourceCol, selectedCol int, groupCols []int) bool {
	for _, merged := range ranges {
		if row < merged.startRow || row > merged.endRow ||
			sourceCol < merged.startCol || sourceCol > merged.endCol ||
			selectedCol < merged.startCol || selectedCol > merged.endCol {
			continue
		}
		covered := 0
		for _, groupCol := range groupCols {
			if groupCol >= merged.startCol && groupCol <= merged.endCol {
				covered++
			}
		}
		if covered > 1 {
			return true
		}
	}
	return false
}

type electiveOption struct {
	Code     string
	Room     string
	Col      int
	Explicit bool
}

func courseFamily(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	for i, r := range code {
		if r < 'A' || r > 'Z' {
			return code[:i]
		}
	}
	return code
}

func slotElectives(rows [][]string, row int, cols []int) []electiveOption {
	options := []electiveOption{}
	seen := map[string]bool{}
	for _, col := range cols {
		if row >= len(rows) || col < 1 || col > len(rows[row]) {
			continue
		}
		first := firstLine(strings.TrimSpace(rows[row][col-1]))
		codes := electiveChoices(first)
		explicit := len(codes) > 1
		if len(codes) == 0 {
			if single := courseCodes(first); len(single) == 1 {
				codes = single
			}
		}
		if len(codes) == 0 {
			continue
		}
		room := ""
		if row+1 < len(rows) && col <= len(rows[row+1]) {
			room = clean(rows[row+1][col-1])
		}
		rooms := []string{}
		if len(codes) > 1 && room != "" {
			for _, value := range strings.Split(room, "/") {
				rooms = append(rooms, strings.TrimSpace(value))
			}
		}
		for i, code := range codes {
			key := baseElective(code)
			if seen[key] {
				continue
			}
			optionRoom := room
			if i < len(rooms) && len(rooms) == len(codes) {
				optionRoom = rooms[i]
			}
			options = append(options, electiveOption{Code: code, Room: optionRoom, Col: col, Explicit: explicit})
			seen[key] = true
		}
	}
	explicitFamilies := map[string]bool{}
	for _, option := range options {
		if option.Explicit {
			explicitFamilies[courseFamily(option.Code)] = true
		}
	}
	if len(explicitFamilies) > 0 {
		filtered := []electiveOption{}
		for _, option := range options {
			if option.Explicit || explicitFamilies[courseFamily(option.Code)] {
				filtered = append(filtered, option)
			}
		}
		return filtered
	}
	counts := map[string]int{}
	for _, option := range options {
		counts[courseFamily(option.Code)]++
	}
	family, max := "", 0
	for name, count := range counts {
		if count > max {
			family, max = name, count
		}
	}
	if max < 2 {
		return nil
	}
	filtered := []electiveOption{}
	for _, option := range options {
		if courseFamily(option.Code) == family {
			filtered = append(filtered, option)
		}
	}
	return filtered
}
func findLectureColumn(rows [][]string, section string) int {
	lectureRow := -1
	for i, row := range rows {
		for _, value := range row {
			if strings.EqualFold(strings.TrimSpace(value), "LECTURE") {
				lectureRow = i
				break
			}
		}
		if lectureRow >= 0 {
			break
		}
	}
	if lectureRow < 0 || lectureRow >= len(rows) {
		return 0
	}
	bestCol, bestLen := 0, 0
	for col, value := range rows[lectureRow] {
		code := strings.TrimSpace(value)
		if i := strings.Index(code, "-"); i >= 0 {
			code = code[:i]
		}
		if code != "" && strings.HasPrefix(strings.ToUpper(section), strings.ToUpper(code)) && len(code) > bestLen {
			bestCol, bestLen = col+1, len(code)
		}
	}
	return bestCol
}
func isPracticalLesson(e event) bool {
	if strings.HasSuffix(strings.ToUpper(strings.TrimSpace(e.Subject)), "P") {
		return true
	}
	for _, option := range e.Options {
		if strings.HasSuffix(strings.ToUpper(strings.TrimSpace(option)), "P") {
			return true
		}
	}
	return false
}
func isLabContinuation(s string) bool {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "LAB" || strings.HasPrefix(s, "LAB ") || strings.HasPrefix(s, "LAB-") || strings.HasPrefix(s, "LAB(") {
		return true
	}
	return len(s) > 3 && strings.HasPrefix(s, "LAB") && s[3] >= '0' && s[3] <= '9'
}
func lessonAt(rows [][]string, row, col int, day, time string, shared bool) (event, bool) {
	if row >= len(rows) || col < 1 || col > len(rows[row]) {
		return event{}, false
	}
	rawSubject := strings.TrimSpace(rows[row][col-1])
	if rawSubject == "" {
		return event{}, false
	}
	subject := firstLine(rawSubject)
	if subject == "" {
		return event{}, false
	}
	room := ""
	if row+1 < len(rows) && col <= len(rows[row+1]) {
		room = clean(rows[row+1][col-1])
	}
	choices := electiveChoices(subject)
	rooms := []string{}
	if len(choices) > 1 {
		for _, part := range strings.Split(room, "/") {
			if value := strings.TrimSpace(part); value != "" {
				rooms = append(rooms, value)
			}
		}
		if len(rooms) != len(choices) {
			rooms = nil
		}
		if len(rooms) > 0 {
			room = rooms[0]
		}
	}
	details := strings.FieldsFunc(rawSubject, func(r rune) bool { return r == '\n' || r == '\r' })
	var extra []string
	for _, line := range details[1:] {
		if value := strings.TrimSpace(line); value != "" && !strings.EqualFold(value, room) {
			extra = append(extra, value)
		}
	}
	e := event{Day: day, Time: time, Subject: subject, SubjectName: strings.Join(extra, " · "), Room: room, SharedLecture: shared}
	if len(choices) > 1 {
		e.Subject = choices[0]
		e.Options = choices
		e.Rooms = rooms
	}
	return e, true
}
func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, err error) { http.Error(w, fmt.Sprint(err), 500) }

const indexHTML = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Timetable Generator</title><style>
:root{font-family:Inter,ui-sans-serif,system-ui,-apple-system,Segoe UI,sans-serif;color:#17202a;background:#f4f6f8}*{box-sizing:border-box}body{margin:0}.wrap{max-width:1120px;margin:0 auto;padding:36px 24px}.top{display:flex;justify-content:space-between;align-items:flex-start;gap:20px}.eyebrow{font-size:12px;letter-spacing:.13em;text-transform:uppercase;color:#556b7e;font-weight:700}h1{margin:7px 0 8px;font-size:34px;letter-spacing:-.04em}.sub{color:#5d6d7e;margin:0}.controls{display:grid;grid-template-columns:1fr 1fr auto;gap:12px;align-items:end;margin:26px 0 22px;padding:18px;background:#fff;border:1px solid #e3e8ec;border-radius:14px;box-shadow:0 8px 24px #1d34400a}label{display:block;font-size:12px;font-weight:700;color:#526271;margin:0 0 6px}select,input,button{font:inherit}select{width:100%;padding:11px 12px;border:1px solid #d6dee5;border-radius:9px;background:#fff;color:#182733}button{border:0;background:#147d70;color:white;font-weight:700;padding:11px 16px;border-radius:9px;cursor:pointer}.status{min-height:24px;color:#a14d21;font-size:13px}.board{overflow:auto;background:#fff;border:1px solid #e1e7eb;border-radius:14px;box-shadow:0 8px 24px #1d34400a}.grid{min-width:820px;display:grid;grid-template-columns:90px repeat(5,minmax(142px,1fr))}.grid>div{padding:10px;border-right:1px solid #edf0f2;border-bottom:1px solid #edf0f2}.head{font-size:12px;font-weight:800;color:#43596b;background:#f8fafb}.hour{font-size:12px;font-weight:700;color:#5c6d7b;display:flex;align-items:center}.cell{min-height:74px}.event{border-radius:9px;background:#e6f4f1;border-left:3px solid #168779;padding:8px 9px;font-size:12px;line-height:1.35}.event strong{display:block;font-size:13px;color:#15564f}.elective-title{font-weight:800;margin:16px 0 8px}.electives{display:grid;gap:7px;max-width:620px;max-height:360px;overflow:auto}.elective-choice{display:flex;align-items:center;gap:9px;background:#fff;border:1px solid #e1e7eb;border-radius:9px;padding:9px 11px;font-size:13px;color:#263845;cursor:pointer}.elective-choice input{width:auto;margin:0;accent-color:#147d70}.room{margin-top:4px;color:#5d746f}.empty{color:#b2bcc3}.foot{margin-top:12px;color:#748391;font-size:12px}@media(max-width:700px){.wrap{padding:22px 14px}.top{display:block}h1{font-size:28px}.controls{grid-template-columns:1fr}}
</style></head><body><main class="wrap"><div class="top"><div><div class="eyebrow">JAN — MAY 2027</div><h1>Timetable Generator</h1><p class="sub">Choose a sheet and class group. Each schedule includes shared lectures and group classes.</p></div></div><section class="controls"><div><label for="sheet">TIMETABLE</label><select id="sheet"></select></div><div><label for="section">CLASS / TUTORIAL GROUP</label><select id="section"></select></div><button id="generate">Show schedule</button></section><section id="electivePanel" hidden><div class="elective-title">Electives — select as many as you want</div><div class="electives" id="electiveList"></div></section><div class="status" id="status"></div><section class="board"><div class="grid" id="grid"></div></section><p class="foot">Select a class/tutorial code from the workbook header. Shared lecture periods appear with the group’s batch classes. Where the workbook lists course alternatives, choose one in the class card and the slot updates immediately.</p></main><script>
const sheet=document.querySelector('#sheet'),section=document.querySelector('#section'),grid=document.querySelector('#grid'),status=document.querySelector('#status'),electivePanel=document.querySelector('#electivePanel'),electiveList=document.querySelector('#electiveList');let sections=[],lastData=null;
async function loadSheets(){const r=await fetch('/api/sheets');if(!r.ok)throw new Error(await r.text());const names=await r.json();sheet.innerHTML=names.map(n=>'<option>'+esc(n)+'</option>').join('');await loadSections()}
async function loadSections(){const r=await fetch('/api/sections?sheet='+encodeURIComponent(sheet.value));sections=await r.json();section.innerHTML=sections.map((x,i)=>'<option value="'+i+'">'+esc(x.label)+' — column '+x.col+'</option>').join('');if(!sections.length)status.textContent='No section headers found on this sheet.';else{status.textContent='';await generate()}}
async function generate(){if(!sections.length)return;const s=sections[+section.value]||sections[0];const r=await fetch('/api/timetable?sheet='+encodeURIComponent(sheet.value)+'&section='+encodeURIComponent(s.label)+'&col='+s.col);if(!r.ok){status.textContent=await r.text();return}render(await r.json())}
function baseChoice(code){return String(code||'').trim().replace(/[LPT]$/i,'').toUpperCase()}
function electiveSelection(data){try{return new Set(JSON.parse(localStorage.getItem('tt-electives:'+data.sheet+':'+data.section)||'[]'))}catch{return new Set()}}
function eventCodes(e,selected){if(e.options&&e.options.length>1){const seen=new Set();return e.options.filter(code=>{const base=baseChoice(code);if(!selected.has(base)||seen.has(base))return false;seen.add(base);return true})}if(e.electiveCourse)return selected.has(baseChoice(e.subject))?[e.subject]:[];return[e.subject||'']}
function render(data){lastData=data;const days=['Monday','Tuesday','Wednesday','Thursday','Friday'],map=new Map(),catalog=new Map();for(const e of data.events){const key=e.day+'|'+e.time;if(!map.has(key))map.set(key,[]);map.get(key).push(e);for(const code of e.options||[]){const base=baseChoice(code);if(base&&!catalog.has(base))catalog.set(base,base)}}for(const e of data.events)e.electiveCourse=!!(e.options&&e.options.length>1)||catalog.has(baseChoice(e.subject));const selected=electiveSelection(data),codes=[...catalog.keys()].sort();electivePanel.hidden=!codes.length;electiveList.innerHTML=codes.map(code=>'<label class="elective-choice"><input type="checkbox" name="electives" value="'+esc(code)+'" data-elective'+(selected.has(code)?' checked':'')+'><span>'+esc(code)+'</span></label>').join('');let html='<div class="head">TIME</div>'+days.map(d=>'<div class="head">'+d.toUpperCase()+'</div>').join('');for(const t of data.times){html+='<div class="hour">'+esc(t)+'</div>';for(const d of days){const list=map.get(d+'|'+t)||[];let content=list.length?'':'<span class="empty">—</span>',drawn=0,electiveSlot=false;for(const e of list){const choices=eventCodes(e,selected);if(!choices.length){electiveSlot=electiveSlot||e.electiveCourse;continue}for(const subject of choices){let room=e.room||'';if(e.options&&e.options.length>1){const i=e.options.findIndex(x=>baseChoice(x)===baseChoice(subject));room=(e.rooms&&e.rooms[i])||room}const kind=/P$/i.test(subject)?'PRACTICAL':/T$/i.test(subject)?'TUTORIAL':'LECTURE';content+='<div class="event">'+(e.continuedPractical?'<small>PRACTICAL · LAB CONTINUED</small>':(e.sharedLecture?'<small>SHARED '+kind+'</small>':''))+'<strong>'+esc(e.subjectName||subject)+'</strong>'+(e.subjectName?'<div class="room">'+esc(subject)+'</div>':'')+(room?'<div class="room">'+esc(room)+'</div>':'')+'</div>';drawn++}}if(!drawn&&electiveSlot)content='<span class="empty">Choose an elective above</span>';html+='<div class="cell">'+content+'</div>'}}grid.innerHTML=html}
function esc(s){return String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))}
electiveList.addEventListener('change',e=>{if(e.target.matches('input[type=checkbox][data-elective]')){const selected=electiveSelection(lastData);if(e.target.checked)selected.add(e.target.value);else selected.delete(e.target.value);localStorage.setItem('tt-electives:'+lastData.sheet+':'+lastData.section,JSON.stringify([...selected]));render(lastData)}});sheet.addEventListener('change',loadSections);section.addEventListener('change',generate);document.querySelector('#generate').addEventListener('click',generate);loadSheets().catch(e=>status.textContent=e.message);
</script></body></html>`
