package app

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
)

// 販売の CSV（21-FR-62・73）。決まりは directory の exportCSV と同じ（UTF-8 の BOM つき、CRLF、先頭に見出し、値に csvSafe）。
// 別のモジュールは import しないので、ここに同じものを持つ（submission の csvSafe と同じ扱い）。

// csvDay は CSV の営業日の書き方。
const csvDay = "2006-01-02"

// csvTotalLabel は合計の行の名前。
const csvTotalLabel = "合計"

// csvAllShopsLabel は全店舗の合計の行の店舗の名前。
const csvAllShopsLabel = "全店舗の合計"

func exportCSV(header []string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\ufeff") // 日本語版 Excel で文字化けしないよう BOM を付ける
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write(safeCells(header)); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if err := w.Write(safeCells(r)); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func safeCells(cells []string) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = csvSafe(c)
	}
	return out
}

// csvSafe は、表計算で式として解釈されうる先頭の文字（= + - @ タブ 改行）に ' を付ける（CSV インジェクション対策）。
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// SalesCSV は店舗の営業日・商品ごとの販売数と売上の CSV（21-FR-62）。
// 見出しは date,product,quantity,sales。営業日ごとに商品の行のあとに合計の行を入れる（product は「合計」）。
func SalesCSV(r *ShopSalesReport) ([]byte, error) {
	header := []string{"date", "product", "quantity", "sales"}
	byDay := map[string][]DayProductSales{}
	for _, p := range r.Products {
		k := p.Day.Format(csvDay)
		byDay[k] = append(byDay[k], p)
	}
	rows := [][]string{}
	for _, t := range r.Totals {
		day := t.Day.Format(csvDay)
		qty := 0
		for _, p := range byDay[day] {
			rows = append(rows, []string{day, p.Name, strconv.Itoa(p.Qty), strconv.Itoa(p.Sales)})
			qty += p.Qty
		}
		rows = append(rows, []string{day, csvTotalLabel, strconv.Itoa(qty), strconv.Itoa(t.Total)})
	}
	return exportCSV(header, rows)
}

// AllSalesCSV は営業日・店舗ごとの注文数と売上の CSV（21-FR-73）。
// 見出しは date,shop_name,orders,sales。営業日ごとに店舗の行のあとに全店舗の合計の行を入れる。
func AllSalesCSV(days []DaySales) ([]byte, error) {
	header := []string{"date", "shop_name", "orders", "sales"}
	rows := [][]string{}
	for _, d := range days {
		day := d.Day.Format(csvDay)
		for _, s := range d.Shops {
			rows = append(rows, []string{day, s.Name, strconv.Itoa(s.Orders), strconv.Itoa(s.Sales)})
		}
		rows = append(rows, []string{day, csvAllShopsLabel, strconv.Itoa(d.TotalOrders), strconv.Itoa(d.TotalSales)})
	}
	return exportCSV(header, rows)
}
