# Timetable Generator

A small local web app that reads the supplied Jan–May 2027 Excel timetable and displays a weekly schedule by sheet and section. It follows the reference project's student flow: choose a timetable/section, view the schedule, and keep it easy to reopen.

## Run

Requires Go 1.22 or newer.

```sh
go run .
```

Open http://localhost:8080. The bundled workbook is loaded from `data/TIME TABLE JAN_TO MAY_2027.xlsx`.

The workbook's class/tutorial labels are read from its headers. Each selection combines shared classes with the selected group's timetable. Elective choices from related tutorial group columns appear in one checkbox list. Select any number; matching timetable slots update together. Practical cells show their course code and lab details; following `LAB` periods repeat the practical entry.

## GitHub Pages

The browser-only version is deployed at https://neon-electron.github.io/timetable-generator/. It supports searchable group selection, shared lectures, click-to-edit timetable cells, subject names, and PNG download. One checkbox list lets you choose multiple electives and updates matching lecture and practical slots. Browser edits are saved locally.
