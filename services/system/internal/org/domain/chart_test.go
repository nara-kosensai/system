package domain

import (
	"reflect"
	"sort"
	"testing"
)

// 旧 Hono の server/src/org/chart.test.ts の写し
// byCodepoint は名前の並びの代わり（照合は app 層のもの。ここでは渡された比較器が使われることだけを見る）
var byCodepoint NameLess = func(a, b string) bool { return a < b }

func buildChart(d []Department, p []Person, l Leadership, u []Unit) Chart {
	return BuildChart(d, p, l, u, byCodepoint)
}

var testDepts = []Department{{ID: 1, Name: "総務部"}, {ID: 2, Name: "模擬店部"}, {ID: 3, Name: "放送部"}}

func sp(s string) *string { return &s }

func gen(dept int) Role { return Role{DepartmentID: dept, Kind: "general"} }

func mgr(dept int, pos *string) Role { return Role{DepartmentID: dept, Kind: "manager", Position: pos} }

func person(id int, name string, roles ...Role) Person {
	return Person{ID: id, Name: name, Roles: roles}
}

func names(ms []Member) []string {
	out := []string{}
	for _, m := range ms {
		out = append(out, m.Name)
	}
	return out
}

// sortedNames は並びを問わない比較のための名前（並びは別の項目で確かめる）
func sortedNames(ms []Member) []string {
	out := names(ms)
	sort.Strings(out)
	return out
}

func sorted(xs ...string) []string {
	sort.Strings(xs)
	return xs
}

func deptOf(c Chart, id int) DepartmentChart {
	for _, d := range c.Departments {
		if d.ID == id {
			return d
		}
	}
	panic("no department")
}

func baseChart() Chart {
	return buildChart(testDepts, []Person{
		person(1, "部長", mgr(1, nil)),
		person(2, "副部長", mgr(1, nil), mgr(2, nil)),
		person(3, "山田", gen(1)),
		person(4, "鈴木", gen(1), gen(2)),
		person(5, "佐藤", mgr(2, nil), gen(3)),
		person(6, "無所属"),
	}, Leadership{DeputyIDs: []int{}}, nil)
}

func TestBuildChartDepartments(t *testing.T) {
	c := baseChart()
	t.Run("部門は登録順に、人がいなくても出す", func(t *testing.T) {
		var got []string
		for _, d := range c.Departments {
			got = append(got, d.Name)
		}
		if !reflect.DeepEqual(got, []string{"総務部", "模擬店部", "放送部"}) {
			t.Errorf("got %v", got)
		}
	})
	t.Run("幹部と一般を分ける", func(t *testing.T) {
		if !reflect.DeepEqual(sortedNames(deptOf(c, 1).Managers), sorted("副部長", "部長")) {
			t.Errorf("managers: %v", names(deptOf(c, 1).Managers))
		}
		if !reflect.DeepEqual(sortedNames(deptOf(c, 1).Members), sorted("山田", "鈴木")) {
			t.Errorf("members: %v", names(deptOf(c, 1).Members))
		}
		if !reflect.DeepEqual(sortedNames(deptOf(c, 2).Managers), sorted("副部長", "佐藤")) {
			t.Errorf("部門2の幹部: %v", names(deptOf(c, 2).Managers))
		}
		if !reflect.DeepEqual(names(deptOf(c, 2).Members), []string{"鈴木"}) {
			t.Errorf("部門2の一般: %v", names(deptOf(c, 2).Members))
		}
		if len(deptOf(c, 3).Managers) != 0 {
			t.Errorf("部門3の幹部がいる")
		}
		if !reflect.DeepEqual(names(deptOf(c, 3).Members), []string{"佐藤"}) {
			t.Errorf("部門3の一般: %v", names(deptOf(c, 3).Members))
		}
	})
	t.Run("掛け持ちの人は、ほかの部門の名前を添える", func(t *testing.T) {
		if got := deptOf(c, 1).Members[indexOf(deptOf(c, 1).Members, 4)].AlsoIn; !reflect.DeepEqual(got, []string{"模擬店部"}) {
			t.Errorf("鈴木: %v", got)
		}
		if got := deptOf(c, 1).Managers[indexOf(deptOf(c, 1).Managers, 2)].AlsoIn; !reflect.DeepEqual(got, []string{"模擬店部"}) {
			t.Errorf("副部長: %v", got)
		}
		if got := deptOf(c, 1).Managers[indexOf(deptOf(c, 1).Managers, 1)].AlsoIn; len(got) != 0 {
			t.Errorf("部長: %v", got)
		}
	})
	t.Run("所属のない人は別に出す", func(t *testing.T) {
		if !reflect.DeepEqual(names(c.Unassigned), []string{"無所属"}) {
			t.Errorf("got %v", names(c.Unassigned))
		}
	})
	t.Run("人数は一人ずつ数え、幹部・一般の役職がある人を数える", func(t *testing.T) {
		// 部長・副部長・佐藤は幹部。山田・鈴木・佐藤は一般。無所属はどちらもない
		if c.Totals != (Totals{People: 6, Managers: 3, General: 3}) {
			t.Errorf("totals = %+v", c.Totals)
		}
	})
	t.Run("代表者がいなければ null", func(t *testing.T) {
		if c.Representative != nil {
			t.Errorf("代表者: %+v", c.Representative)
		}
	})
}

func indexOf(ms []Member, id int) int {
	for i, m := range ms {
		if m.ID == id {
			return i
		}
	}
	return -1
}

func TestBuildChartOrdersByName(t *testing.T) {
	// 並びは渡された比較器に従う（コードポイント順。日本語・数字の順は org/app で確かめる）
	c := buildChart(testDepts, []Person{
		person(1, "さとう", gen(1)),
		person(2, "あべ", gen(1)),
		person(3, "10番", gen(1)),
		person(4, "2番", gen(1)),
	}, Leadership{DeputyIDs: []int{}}, nil)
	if got := names(deptOf(c, 1).Members); !reflect.DeepEqual(got, []string{"10番", "2番", "あべ", "さとう"}) {
		t.Errorf("got %v", got)
	}
}

func TestBuildChartPositions(t *testing.T) {
	c := buildChart(testDepts, []Person{
		person(1, "総務部長", mgr(1, sp("部長"))),
		person(2, "兼務", mgr(1, sp("副部長")), mgr(2, sp("部長"))),
		person(3, "ポジションなし", mgr(1, nil)),
		person(4, "一般", gen(1)),
	}, Leadership{DeputyIDs: []int{}}, nil)
	d1 := deptOf(c, 1)
	pos := func(id int, d DepartmentChart) *string {
		if i := indexOf(d.Managers, id); i >= 0 {
			return d.Managers[i].Position
		}
		return nil
	}
	if p := pos(1, d1); p == nil || *p != "部長" {
		t.Errorf("1: %v", p)
	}
	if p := pos(2, d1); p == nil || *p != "副部長" {
		t.Errorf("2 (部門1): %v", p)
	}
	if p := pos(2, deptOf(c, 2)); p == nil || *p != "部長" {
		t.Errorf("2 (部門2): %v", p)
	}
	if p := pos(3, d1); p != nil {
		t.Errorf("3: %v", *p)
	}
	if d1.Members[0].Position != nil {
		t.Errorf("一般役職には役職名を付けない")
	}
	// 幹部は役職名が短い人を先に（役職のない人は長さ0で最初。旧 Hono と同じ）
	if got := []int{d1.Managers[0].ID, d1.Managers[1].ID, d1.Managers[2].ID}; !reflect.DeepEqual(got, []int{3, 1, 2}) {
		t.Errorf("役職名の短い順になっていない: %v", got)
	}
}

func TestBuildChartRepresentative(t *testing.T) {
	people := []Person{person(1, "代表", gen(1), gen(2)), person(2, "山田")}
	c := buildChart(testDepts, people, Leadership{RepresentativeID: intp(1), DeputyIDs: []int{}}, nil)
	if c.Representative == nil || c.Representative.ID != 1 || c.Representative.Name != "代表" || len(c.Representative.AlsoIn) != 0 || c.Representative.Position != nil {
		t.Errorf("representative = %+v", c.Representative)
	}
	// 代表者も、所属する部門のブロックには、ふつうに入る
	if got := deptOf(c, 1).Members; len(got) != 1 || got[0].ID != 1 {
		t.Errorf("部門1: %v", got)
	}
	gone := buildChart(testDepts, []Person{person(2, "山田")}, Leadership{RepresentativeID: intp(99), DeputyIDs: []int{}}, nil)
	if gone.Representative != nil {
		t.Errorf("削除された代表者が出た")
	}
}

func intp(i int) *int { return &i }

func TestBuildChartDeputies(t *testing.T) {
	people := []Person{
		person(1, "代表"),
		person(2, "よしだ"),
		person(3, "あべ"),
		person(4, "山田", gen(1)),
	}
	lead := func(rep *int, deputies ...int) Chart {
		return buildChart(testDepts, people, Leadership{RepresentativeID: rep, DeputyIDs: deputies}, nil)
	}
	t.Run("代表者の下に、名前順で並ぶ", func(t *testing.T) {
		if got := names(lead(intp(1), 2, 3).Deputies); !reflect.DeepEqual(got, []string{"あべ", "よしだ"}) {
			t.Errorf("got %v", got)
		}
	})
	t.Run("代表者がいなければ、保存されていても出さない", func(t *testing.T) {
		if len(lead(nil, 2, 3).Deputies) != 0 {
			t.Errorf("代表者なしで出た")
		}
		if len(lead(intp(99), 2).Deputies) != 0 {
			t.Errorf("代表者のユーザーが消えたときも出さない")
		}
	})
	t.Run("代表者本人・重複・いない人は除く", func(t *testing.T) {
		var ids []int
		for _, m := range lead(intp(1), 1, 2, 2, 99).Deputies {
			ids = append(ids, m.ID)
		}
		if !reflect.DeepEqual(ids, []int{2}) {
			t.Errorf("got %v", ids)
		}
	})
	t.Run("部門の所属は、ふつうに入る", func(t *testing.T) {
		c := lead(intp(1), 4)
		if got := deptOf(c, 1).Members; len(got) != 1 || got[0].ID != 4 {
			t.Errorf("got %v", got)
		}
	})
}

func TestBuildChartDirectReports(t *testing.T) {
	people := []Person{
		person(1, "代表"),
		person(2, "よしだ"),
		person(3, "あべ", gen(1)),
		person(4, "副"),
	}
	title := func(s string) *string { return &s }
	lead := func(rep *int, direct []DirectReport, deputies ...int) Chart {
		return buildChart(testDepts, people, Leadership{RepresentativeID: rep, DeputyIDs: deputies, DirectReports: direct}, nil)
	}
	t.Run("役目つきで、名前順に並ぶ", func(t *testing.T) {
		c := lead(intp(1), []DirectReport{{UserID: 2, Title: title("会計")}, {UserID: 3}})
		if len(c.DirectReports) != 2 || c.DirectReports[0].Name != "あべ" || c.DirectReports[0].Position != nil ||
			c.DirectReports[1].Name != "よしだ" || c.DirectReports[1].Position == nil || *c.DirectReports[1].Position != "会計" {
			t.Errorf("got %+v", c.DirectReports)
		}
	})
	t.Run("代表者がいなければ出さない", func(t *testing.T) {
		if len(lead(nil, []DirectReport{{UserID: 2, Title: title("会計")}}).DirectReports) != 0 ||
			len(lead(intp(99), []DirectReport{{UserID: 2, Title: title("会計")}}).DirectReports) != 0 {
			t.Errorf("代表者なしで出た")
		}
	})
	t.Run("代表者・副代表者・重複・いない人は除く", func(t *testing.T) {
		c := lead(intp(1), []DirectReport{
			{UserID: 1, Title: title("x")},
			{UserID: 4, Title: title("x")},
			{UserID: 2, Title: title("会計")},
			{UserID: 2, Title: title("書記")},
			{UserID: 99, Title: title("x")},
		}, 4)
		if len(c.DirectReports) != 1 || c.DirectReports[0].ID != 2 || *c.DirectReports[0].Position != "会計" {
			t.Errorf("got %+v", c.DirectReports)
		}
	})
	t.Run("部門の所属は、ふつうに入る", func(t *testing.T) {
		c := lead(intp(1), []DirectReport{{UserID: 3, Title: title("会計")}})
		if got := deptOf(c, 1).Members; len(got) != 1 || got[0].ID != 3 {
			t.Errorf("got %v", got)
		}
	})
}

func TestBuildChartUnits(t *testing.T) {
	units := []Unit{{ID: 10, DepartmentID: 1, Name: "企画班"}, {ID: 11, DepartmentID: 1, Name: "会計班"}}
	c := buildChart(testDepts, []Person{
		person(1, "班長", Role{DepartmentID: 1, Kind: "manager", Position: sp("班長"), UnitID: intp(10)}),
		person(2, "班員", Role{DepartmentID: 1, Kind: "general", UnitID: intp(10)}),
		person(3, "部員", gen(1)),
		// 消えた課・班の役職は、部門の直下に出す
		person(4, "消えた班", Role{DepartmentID: 1, Kind: "general", UnitID: intp(99)}),
	}, Leadership{DeputyIDs: []int{}}, units)
	d := deptOf(c, 1)
	if len(d.Units) != 2 || d.Units[0].Name != "企画班" || d.Units[1].Name != "会計班" {
		t.Fatalf("units = %+v", d.Units)
	}
	if got := names(d.Units[0].Managers); !reflect.DeepEqual(got, []string{"班長"}) {
		t.Errorf("班長: %v", got)
	}
	if got := names(d.Units[0].Members); !reflect.DeepEqual(got, []string{"班員"}) {
		t.Errorf("班員: %v", got)
	}
	if len(d.Units[1].Members) != 0 || len(d.Units[1].Managers) != 0 {
		t.Errorf("空の班に所属者がいる")
	}
	if got := sortedNames(d.Members); !reflect.DeepEqual(got, sorted("消えた班", "部員")) {
		t.Errorf("部門の直下: %v", got)
	}
	// 課・班に属する人は、部門の直下に出ない
	for _, m := range d.Members {
		if m.ID == 2 || m.ID == 1 {
			t.Errorf("課・班の人が部門の直下に出た: %v", m)
		}
	}
}
