package terraform

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pterm/pterm"
)

var logOutput io.Writer = os.Stdout

// logToStderr keeps stdout free for a document. Call the result to undo it.
func logToStderr() (restore func()) {
	previous := logOutput
	logOutput = os.Stderr
	return func() { logOutput = previous }
}

// These ensure consistent styling across all Terraform commands.
func RedText(text string) string    { return pterm.FgRed.Sprint(text) }
func GreenText(text string) string  { return pterm.FgGreen.Sprint(text) }
func YellowText(text string) string { return pterm.FgYellow.Sprint(text) }
func CyanText(text string) string   { return pterm.FgLightCyan.Sprint(text) }
func GreyText(text string) string   { return pterm.FgGray.Sprint(text) }

// logTime returns the current time formatted as HH:MM:SS
func logTime() string {
	return time.Now().Format("15:04:05")
}

// Info prints informational messages in cyan
func Info(message string, args ...interface{}) {
	timestamp := pterm.LightCyan(logTime())
	text := fmt.Sprintf(message, args...)
	_, _ = fmt.Fprintf(logOutput, "%s ℹ %s\n", timestamp, text)
}

// Success prints success messages in green
func Success(message string, args ...interface{}) {
	timestamp := pterm.LightGreen(logTime())
	text := fmt.Sprintf(message, args...)
	coloredText := pterm.LightGreen(text)
	_, _ = fmt.Fprintf(logOutput, "%s ✔ %s\n", timestamp, coloredText)
}

// Warn prints warning messages in yellow
func Warn(message string, args ...interface{}) {
	timestamp := pterm.Yellow(logTime())
	text := fmt.Sprintf(message, args...)
	coloredText := pterm.Yellow(text)
	_, _ = fmt.Fprintf(logOutput, "%s ⚠ %s\n", timestamp, coloredText)
}

// Error prints error messages in red
func Error(message string, args ...interface{}) {
	timestamp := pterm.LightRed(logTime())
	text := fmt.Sprintf(message, args...)
	coloredText := pterm.LightRed(text)
	_, _ = fmt.Fprintf(logOutput, "%s ✖ %s\n", timestamp, coloredText)
}

// Step prints step or progress messages in blue
func Step(message string, args ...interface{}) {
	timestamp := pterm.LightBlue(logTime())
	text := fmt.Sprintf(message, args...)
	coloredText := pterm.LightBlue(text)
	_, _ = fmt.Fprintf(logOutput, "%s ▶ %s\n", timestamp, coloredText)
}

// Warning prints a warning message
func Warning(format string, args ...interface{}) {
	pterm.Warning.Printf(format+"\n", args...)
}
