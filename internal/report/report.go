// Package report contains the aggregated data delivered to the offline editor.
package report

type Row struct {
	Date   string `json:"date"`
	Model  string `json:"model"`
	Tokens string `json:"tokens"`
}

type Source struct {
	Name    string `json:"name"`
	Rows    []Row  `json:"rows"`
	Errors  int    `json:"errors"`
	Skipped int    `json:"skipped"`
	Files   int    `json:"files"`
}
