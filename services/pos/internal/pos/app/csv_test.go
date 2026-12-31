package app

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSalesCSV(t *testing.T) {
	d1 := time.Date(2027, 11, 3, 0, 0, 0, 0, time.UTC)
	d2 := d1.AddDate(0, 0, 1)
	y, drink := uuid.New(), uuid.New()
	rep := &ShopSalesReport{
		Products: []DayProductSales{
			{Day: d1, ProductID: y, Name: "焼きそば", Qty: 3, Sales: 900},
			{Day: d1, ProductID: drink, Name: "=cmd", Qty: 1, Sales: 100},
			{Day: d2, ProductID: y, Name: "焼きそば", Qty: 1, Sales: 300},
		},
		Totals: []DayTotal{{Day: d1, Orders: 2, Total: 1000}, {Day: d2, Orders: 1, Total: 300}},
	}
	got, err := SalesCSV(rep)
	if err != nil {
		t.Fatal(err)
	}
	want := "\ufeffdate,product,quantity,sales\r\n" +
		"2027-11-03,焼きそば,3,900\r\n" +
		"2027-11-03,'=cmd,1,100\r\n" +
		"2027-11-03,合計,4,1000\r\n" +
		"2027-11-04,焼きそば,1,300\r\n" +
		"2027-11-04,合計,1,300\r\n"
	if string(got) != want {
		t.Fatalf("販売の CSV:\n%q\nwant\n%q", got, want)
	}
}

func TestSalesCSVEmptyHasHeaderOnly(t *testing.T) {
	got, err := SalesCSV(&ShopSalesReport{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "\ufeffdate,product,quantity,sales\r\n"; string(got) != want {
		t.Fatalf("空の CSV: %q", got)
	}
}

func TestAllSalesCSV(t *testing.T) {
	d1 := time.Date(2027, 11, 3, 0, 0, 0, 0, time.UTC)
	days := []DaySales{{Day: d1, TotalOrders: 3, TotalSales: 1500, Shops: []ShopDaySales{
		{Day: d1, ShopID: uuid.New(), Name: "4S 焼きそば", Orders: 2, Sales: 1000},
		{Day: d1, ShopID: uuid.New(), Name: "ほか, 店", Orders: 1, Sales: 500},
	}}}
	got, err := AllSalesCSV(days)
	if err != nil {
		t.Fatal(err)
	}
	want := "\ufeffdate,shop_name,orders,sales\r\n" +
		"2027-11-03,4S 焼きそば,2,1000\r\n" +
		"2027-11-03,\"ほか, 店\",1,500\r\n" +
		"2027-11-03,全店舗の合計,3,1500\r\n"
	if string(got) != want {
		t.Fatalf("全店舗の CSV:\n%q\nwant\n%q", got, want)
	}
}

func TestGroupDays(t *testing.T) {
	d1 := time.Date(2027, 11, 3, 0, 0, 0, 0, time.UTC)
	d2 := d1.AddDate(0, 0, 1)
	got := groupDays([]ShopDaySales{
		{Day: d1, Name: "a", Orders: 1, Sales: 100},
		{Day: d1, Name: "b", Orders: 2, Sales: 200},
		{Day: d2, Name: "a", Orders: 3, Sales: 300},
	})
	if len(got) != 2 || len(got[0].Shops) != 2 || got[0].TotalOrders != 3 || got[0].TotalSales != 300 ||
		len(got[1].Shops) != 1 || got[1].TotalSales != 300 {
		t.Fatalf("営業日ごと: %+v", got)
	}
	if empty := groupDays(nil); len(empty) != 0 {
		t.Fatalf("空: %+v", empty)
	}
}
