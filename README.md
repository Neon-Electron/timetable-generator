# Timetable Generator

A small local web app that reads the supplied Jan–May 2027 Excel timetable and displays a weekly schedule by sheet and section. It follows the reference project's student flow: choose a timetable/section, view the schedule, and keep it easy to reopen.

## Run

Requires Go 1.22 or newer.

```sh
go run .
```

Open http://localhost:8080. The bundled workbook is loaded from `data/TIME TABLE JAN_TO MAY_2027.xlsx`.

The workbook's class/tutorial labels are read from its headers. Each selection combines shared classes with the selected group's timetable. Elective choices come from the selected tutorial group's related group columns, including slash-separated options. Practical cells show their course code and lab details; following `LAB` periods repeat the practical entry.

## GitHub Pages

The browser-only version is deployed at https://neon-electron.github.io/timetable-generator/. It supports searchable group selection, shared lectures, click-to-edit timetable cells, subject names, and PNG download. Elective radio choices come from the selected group's workbook entries and update matching lecture and practical slots. Browser edits are saved locally.
