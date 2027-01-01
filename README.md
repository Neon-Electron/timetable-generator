# Timetable Generator

A small local web app that reads the supplied Jan–May 2027 Excel timetable and displays a weekly schedule by sheet and section. It follows the reference project's student flow: choose a timetable/section, view the schedule, and keep it easy to reopen.

## Run

Requires Go 1.22 or newer.

```sh
go run .
```

Open http://localhost:8080. The attached workbook is loaded by default from `data/TIME TABLE JAN_TO MAY_2027.xlsx`. Use **Upload another workbook** to load another `.xlsx` file.

The workbook's class/tut group labels are read from the tutorial headers. Each selection includes the shared parent lecture schedule and its batch-specific timetable column, following the reference project's class-based selection model. A class card shows the course entry and the detail (usually room or instructor) in the row beneath it. When a timetable cell contains slash-separated course alternatives, an Elective selector appears; choosing an option updates that slot and its matching room immediately. Choices are saved in the browser for that sheet and section.

## GitHub Pages

The browser-only version is deployed at https://neon-electron.github.io/timetable-generator/. Its UI follows the ACMTimeTable group-selection and schedule-page workflow with a distinct design. It supports searchable group selection, shared lectures, worksheet cell editing, elective dropdowns, subject display names, and PNG download. Browser edits are saved locally in that browser.

The Pages UI uses a class-group selection screen followed by a dedicated schedule view, based on the selection-to-schedule flow in [ACMTimeTable](https://github.com/Bhup-GitHUB/ACMTimeTable). Elective choices are presented as dropdowns above the timetable; each choice updates the corresponding schedule slot.

The schedule view uses cell-level editing: click a class or empty slot to edit its course name, code, location, and type. Electives appear as radio choices; matching class variants across lecture and lab slots update together.
