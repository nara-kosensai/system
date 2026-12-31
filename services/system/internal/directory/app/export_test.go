package app

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func TestExportCSVHeadersBOMAndCRLF(t *testing.T) {
	cases := []struct {
		name   string
		out    func() ([]byte, error)
		header string
	}{
		{"people", func() ([]byte, error) { return PeopleCSV(nil) }, "id,display_name,kana,email,affiliation,student_no,grade,course,class_name"},
		{"staff", func() ([]byte, error) { return StaffCSV(nil) }, "person_id,display_name,department,position"},
		{"participations", func() ([]byte, error) { return ParticipationsCSV(nil) }, "organization_name,organization_kind,participation_id,kind,name,status,location,owner_department,customer_code"},
		{"memberships", func() ([]byte, error) { return MembershipsCSV(nil) }, "団体,参加,種類,氏名,メール,役割"},
	}
	for _, c := range cases {
		out, err := c.out()
		if err != nil {
			t.Fatal(err)
		}
		want := "\ufeff" + c.header + "\r\n"
		if string(out) != want {
			t.Fatalf("%s: 空の書き出し %q、want %q", c.name, out, want)
		}
	}
}

func TestPeopleCSVRowsAndEscaping(t *testing.T) {
	id := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	grade := 2
	class := "2組"
	dept := "=情報"
	rows := []PersonRow{
		{ID: id, DisplayName: "山田 太郎", Kana: "やまだ たろう", Email: "a@example.test", Affiliation: "student", StudentNo: "24001", Grade: &grade, ClassName: &class, Department: &dept},
		{ID: id, DisplayName: "+先生", Email: "t@example.test", Affiliation: "teacher"},
	}
	out, err := PeopleCSV(rows)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\r\n"), "\r\n")
	if len(lines) != 3 {
		t.Fatalf("行数 %d: %q", len(lines), out)
	}
	if lines[1] != "00000000-0000-4000-8000-000000000001,山田 太郎,やまだ たろう,a@example.test,student,24001,2,'=情報,2組" {
		t.Fatalf("1行目: %q", lines[1])
	}
	// 学年などがない人は空の欄。先頭の + は ' で守る
	if lines[2] != "00000000-0000-4000-8000-000000000001,'+先生,,t@example.test,teacher,,,," {
		t.Fatalf("2行目: %q", lines[2])
	}
}

func TestStaffAndParticipationsCSVEscapeFormulas(t *testing.T) {
	out, err := StaffCSV([]StaffRow{{PersonID: uuid.Nil, DisplayName: "-田中", Department: "@総務", Position: "chair"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "'-田中,'@総務,chair") {
		t.Fatalf("スタッフ: %q", out)
	}
	out, err = ParticipationsCSV([]ParticipationRow{{OrganizationName: "=団体", OrganizationKind: "club", Kind: domain.KindShop, Name: "焼きそば", Status: "confirmed", Location: "体育館", OwnerDepartment: "総務", CustomerCode: "C-001"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "'=団体,club,00000000-0000-0000-0000-000000000000,shop,焼きそば,confirmed,体育館,総務,C-001") {
		t.Fatalf("参加: %q", out)
	}
}

func TestMembershipsCSVKeepsImportColumnsAfterOrganization(t *testing.T) {
	out, err := MembershipsCSV([]MembershipRow{{OrganizationName: "2年1組", ParticipationName: "焼きそば", Kind: domain.KindShop,
		DisplayName: "山田 太郎", Email: "a@example.test", Role: domain.RoleSeller}})
	if err != nil {
		t.Fatal(err)
	}
	// 取込の見出し（参加,種類,氏名,メール,役割）は、先頭の団体の列を外せば一致する
	rest := strings.SplitN(string(out), "\r\n", 3)[1]
	if rest != "2年1組,焼きそば,shop,山田 太郎,a@example.test,seller" {
		t.Fatalf("所属: %q", rest)
	}
	cols := strings.Split(strings.TrimPrefix(strings.SplitN(string(out), "\r\n", 2)[0], "\ufeff"), ",")
	if strings.Join(cols[1:], ",") != "参加,種類,氏名,メール,役割" {
		t.Fatalf("取込の見出しと合わない: %v", cols)
	}
}

func TestGroupPeopleByOrganization(t *testing.T) {
	orgA, orgB := uuid.MustParse("00000000-0000-4000-8000-00000000000a"), uuid.MustParse("00000000-0000-4000-8000-00000000000b")
	ayama := PersonRow{ID: uuid.MustParse("00000000-0000-4000-8000-000000000001"), DisplayName: "山田", Kana: "やまだ"}
	asato := PersonRow{ID: uuid.MustParse("00000000-0000-4000-8000-000000000002"), DisplayName: "佐藤", Kana: "さとう"}
	noKana := PersonRow{ID: uuid.MustParse("00000000-0000-4000-8000-000000000003"), DisplayName: "いのうえ"}
	pa := uuid.MustParse("00000000-0000-4000-8000-0000000000a1")
	pb := uuid.MustParse("00000000-0000-4000-8000-0000000000b1")

	rows := []PeopleMembershipRow{
		{Person: ayama, OrganizationID: orgB, OrganizationName: "模擬店", OrganizationKind: "club", ParticipationID: pb, Kind: domain.KindShop, Role: domain.RoleSeller},
		{Person: asato, OrganizationID: orgA, OrganizationName: "2年1組", OrganizationKind: "class", ParticipationID: pa, Kind: domain.KindExhibit, Role: domain.RoleMember},
		{Person: ayama, OrganizationID: orgB, OrganizationName: "模擬店", OrganizationKind: "club", ParticipationID: pb, Kind: domain.KindShop, Role: domain.RoleCook},
		{Person: noKana, OrganizationID: orgA, OrganizationName: "2年1組", OrganizationKind: "class", ParticipationID: pa, Kind: domain.KindExhibit, Role: domain.RoleMember},
	}
	groups := GroupPeopleByOrganization(rows)
	if len(groups) != 2 {
		t.Fatalf("団体の数 %d", len(groups))
	}
	// 団体は名前の順
	if groups[0].Organization.Name != "2年1組" || groups[1].Organization.Name != "模擬店" {
		t.Fatalf("団体の順: %+v", groups)
	}
	// 人はかな（なければ氏名）の順。いのうえ（かななし）→佐藤（さとう）
	a := groups[0].Members
	if len(a) != 2 || a[0].Person.DisplayName != "いのうえ" || a[1].Person.DisplayName != "佐藤" {
		t.Fatalf("1組の人: %+v", a)
	}
	// 模擬店の山田は、同じ団体の二つの役割を一人にまとめる
	m := groups[1].Members
	if len(m) != 1 || len(m[0].Participations) != 2 {
		t.Fatalf("模擬店の人: %+v", m)
	}
	if m[0].Participations[0].Role != domain.RoleSeller || m[0].Participations[1].Role != domain.RoleCook {
		t.Fatalf("役割: %+v", m[0].Participations)
	}
}

func TestUnaffiliatedGroupHasNoOrganization(t *testing.T) {
	g := UnaffiliatedGroup([]PersonRow{{DisplayName: "佐藤", Kana: "さとう"}, {DisplayName: "いのうえ"}})
	if g.Organization != nil {
		t.Fatalf("団体は nil のはず: %+v", g.Organization)
	}
	if len(g.Members) != 2 || g.Members[0].Person.DisplayName != "いのうえ" || g.Members[1].Person.DisplayName != "佐藤" {
		t.Fatalf("人: %+v", g.Members)
	}
	if g.Members[0].Participations == nil {
		t.Fatal("参加は空の配列で返す")
	}
}
