//go:build !testdriver

package main

// Чистий Go-драйвер SQLite: не потребує CGO чи встановленого sqlite.
import _ "modernc.org/sqlite"

const sqliteDriverName = "sqlite"
