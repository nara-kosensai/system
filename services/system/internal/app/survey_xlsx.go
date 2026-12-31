package app

import (
	"net/http"
	"strconv"

	"github.com/fumikun/hr/libs/go/platform/httpx"
)

// xlsxDownload は XLSX の応答（アンケートの回答の出力。11-FR-76）。
type xlsxDownload struct {
	name string
	body []byte
}

const xlsxContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func (d xlsxDownload) write(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", xlsxContentType)
	w.Header().Set("Content-Disposition", httpx.ContentDisposition("attachment", d.name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(d.body)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(d.body)
	return err
}

// VisitExportSurveyResponsesXlsxResponse は XLSX の応答を書く。
func (d xlsxDownload) VisitExportSurveyResponsesXlsxResponse(w http.ResponseWriter) error {
	return d.write(w)
}
