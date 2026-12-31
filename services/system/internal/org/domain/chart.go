// Package domain は組織図（旧 Hono の org/chart.ts）の規則。DB と HTTP に依存しない（16-FR-50）。
// 表示の形（部門ごとの幹部・一般・課班、代表者・副代表者・直属、所属のない人）は旧 Hono のままにする。
package domain

import (
	"sort"
	"unicode/utf16"
)

// Role は人の部門の役職。Kind は "general" か "manager"。
type Role struct {
	DepartmentID int
	Kind         string
	Position     *string
	UnitID       *int
}

// Person は組織図に出す人（メールアドレスは持たない）。
type Person struct {
	ID int
	// PersonID は person の ID（アイコンの写真を引くのに使う。なければ nil。domain は uuid を import しない）
	PersonID *[16]byte
	Name     string
	Roles    []Role
}

// Department は部門。並びは登録順（ID 順）。
type Department struct {
	ID   int
	Name string
}

// Unit は部門の中の課・班。
type Unit struct {
	ID           int
	DepartmentID int
	Name         string
}

// DirectReport は代表者に直属する人と、その役目（任意）。
type DirectReport struct {
	UserID int
	Title  *string
}

// Leadership は組織の代表者・副代表者・直属。
type Leadership struct {
	RepresentativeID *int
	DeputyIDs        []int
	DirectReports    []DirectReport
}

// Member は組織図の一人。AlsoIn は同じ区分で他にも所属している部門名（掛け持ちの把握用）。
type Member struct {
	ID       int
	PersonID *[16]byte
	Name     string
	AlsoIn   []string
	Position *string
}

// UnitChart は課・班と、その所属者。
type UnitChart struct {
	ID       int
	Name     string
	Managers []Member
	Members  []Member
}

// DepartmentChart は部門と、その中の幹部・一般・課班。
type DepartmentChart struct {
	ID       int
	Name     string
	Managers []Member
	Members  []Member
	Units    []UnitChart
}

// Totals は人数。
type Totals struct {
	People   int
	Managers int
	General  int
}

// Chart は組織図。
type Chart struct {
	Representative *Member
	Deputies       []Member
	DirectReports  []Member
	Departments    []DepartmentChart
	Unassigned     []Member
	Totals         Totals
}

// jsLen は JavaScript の文字列の長さ（UTF-16 の単位）。役職の長さで並べるのに使う。
func jsLen(s string) int {
	n := 0
	for _, r := range s {
		l := utf16.RuneLen(r)
		if l < 0 {
			l = 1 // 不正な文字は置換文字（1単位）として数える
		}
		n += l
	}
	return n
}

func posLen(m Member) int {
	if m.Position == nil {
		return 0
	}
	return jsLen(*m.Position)
}

// NameLess は名前の並び（a が b より前なら true）。旧 Hono は localeCompare(…, 'ja', {numeric: true}) を使っていた。
// 照合（x/text）は domain の外（app）で作って渡す。
type NameLess func(a, b string) bool

// BuildChart は組織図を作る。部門の並びは渡された順（登録順）。
// 課・班に属する人は、部門の直下ではなく、その課・班の中に入れる。
func BuildChart(departments []Department, persons []Person, lead Leadership, units []Unit, nameLess NameLess) Chart {
	byName := func(a, b Member) bool { return nameLess(a.Name, b.Name) }
	deptName := map[int]string{}
	for _, d := range departments {
		deptName[d.ID] = d.Name
	}
	placed := map[int]bool{}
	// member は kind の役職の所属を作る（同じ区分で、ほかの部門の名前を添える）
	member := func(p Person, kind string, exceptDept int, position *string) Member {
		m := Member{ID: p.ID, PersonID: p.PersonID, Name: p.Name, AlsoIn: []string{}, Position: position}
		for _, r := range p.Roles {
			if r.Kind != kind || r.DepartmentID == exceptDept {
				continue
			}
			if n, ok := deptName[r.DepartmentID]; ok {
				m.AlsoIn = append(m.AlsoIn, n)
			}
		}
		return m
	}
	chart := []DepartmentChart{}
	for _, d := range departments {
		unitIDs := map[int]bool{}
		for _, x := range units {
			if x.DepartmentID == d.ID {
				unitIDs[x.ID] = true
			}
		}
		// unitID が nil なら部門の直下（課・班に属さない人）
		inDept := func(kind string, unitID *int) []Member {
			var out []Member
			for _, p := range persons {
				role := findRole(p, d.ID, kind)
				if role == nil {
					continue
				}
				var roleUnit *int
				if role.UnitID != nil && unitIDs[*role.UnitID] {
					roleUnit = role.UnitID
				}
				if !sameUnit(roleUnit, unitID) {
					continue
				}
				placed[p.ID] = true
				var pos *string
				if kind == "manager" {
					pos = role.Position
				}
				out = append(out, member(p, kind, d.ID, pos))
			}
			return sortMembers(out, kind, byName)
		}
		dc := DepartmentChart{ID: d.ID, Name: d.Name, Units: []UnitChart{}}
		dc.Managers = inDept("manager", nil)
		dc.Members = inDept("general", nil)
		for _, x := range units {
			if x.DepartmentID != d.ID {
				continue
			}
			id := x.ID
			dc.Units = append(dc.Units, UnitChart{
				ID: x.ID, Name: x.Name,
				Managers: inDept("manager", &id),
				Members:  inDept("general", &id),
			})
		}
		chart = append(chart, dc)
	}
	c := Chart{Departments: chart, Deputies: []Member{}, DirectReports: []Member{}}
	// 代表者・副代表者は組織の最上位の肩書き。部門の所属とは別なので、部門の情報は付けない
	top := func(id int, position *string) *Member {
		for _, p := range persons {
			if p.ID == id {
				return &Member{ID: p.ID, PersonID: p.PersonID, Name: p.Name, AlsoIn: []string{}, Position: position}
			}
		}
		return nil
	}
	if lead.RepresentativeID != nil {
		c.Representative = top(*lead.RepresentativeID, nil)
	}
	if rep := c.Representative; rep != nil {
		// 代表者と同じ人、重複、いない人は除く
		for i, id := range lead.DeputyIDs {
			if id == rep.ID || contains(lead.DeputyIDs[:i], id) {
				continue
			}
			if m := top(id, nil); m != nil {
				c.Deputies = append(c.Deputies, *m)
			}
		}
		sortByName(c.Deputies, byName)
		// 直属も、代表者・副代表者と同じ人、重複、いない人は除く
		for i, r := range lead.DirectReports {
			if r.UserID == rep.ID || contains(lead.DeputyIDs, r.UserID) || firstIndexOf(lead.DirectReports, r.UserID) != i {
				continue
			}
			if m := top(r.UserID, r.Title); m != nil {
				c.DirectReports = append(c.DirectReports, *m)
			}
		}
		sortByName(c.DirectReports, byName)
	}
	c.Unassigned = []Member{}
	for _, p := range persons {
		if !placed[p.ID] {
			c.Unassigned = append(c.Unassigned, member(p, "general", -1, nil))
		}
	}
	sortByName(c.Unassigned, byName)
	for _, p := range persons {
		if hasKind(p, "manager") {
			c.Totals.Managers++
		}
		if hasKind(p, "general") {
			c.Totals.General++
		}
	}
	c.Totals.People = len(persons)
	return c
}

// sortMembers は幹部なら役職の短い人を先に（同じなら名前順）、一般なら名前順にする。
func sortMembers(ms []Member, kind string, byName func(a, b Member) bool) []Member {
	if ms == nil {
		ms = []Member{}
	}
	sort.SliceStable(ms, func(i, j int) bool {
		if kind == "manager" && posLen(ms[i]) != posLen(ms[j]) {
			return posLen(ms[i]) < posLen(ms[j])
		}
		return byName(ms[i], ms[j])
	})
	return ms
}

func sortByName(ms []Member, byName func(a, b Member) bool) {
	sort.SliceStable(ms, func(i, j int) bool { return byName(ms[i], ms[j]) })
}

func findRole(p Person, deptID int, kind string) *Role {
	for i := range p.Roles {
		if p.Roles[i].DepartmentID == deptID && p.Roles[i].Kind == kind {
			return &p.Roles[i]
		}
	}
	return nil
}

func hasKind(p Person, kind string) bool {
	for _, r := range p.Roles {
		if r.Kind == kind {
			return true
		}
	}
	return false
}

func sameUnit(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func contains(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func firstIndexOf(rs []DirectReport, userID int) int {
	for i, r := range rs {
		if r.UserID == userID {
			return i
		}
	}
	return -1
}
