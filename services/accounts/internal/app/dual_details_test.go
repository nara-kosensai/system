package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/api"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
)

// 承認の一覧に出す申請の中身。対象（アプリ・接続先・鍵・人の名前）が出て、秘密は出ない。
func TestDualDetailsShowTargetsWithoutSecrets(t *testing.T) {
	clientData := []byte(`{"id":"hr-web","name":"KOS","kind":"confidential","firstParty":true,
		"redirectUris":["https://hr.example.test/cb"],"allowedScopes":["openid"],"accessTokenTtlSeconds":300,
		"authMethod":"client_secret_basic"}`)
	out := toDual(idapp.DualRequest{ID: uuid.New(), Action: "oidc.client.create", Data: clientData, Status: "pending", PersonName: ""})
	if out.Client == nil || out.Client.Name != "KOS" || out.ClientId == nil || *out.ClientId != "hr-web" {
		t.Fatalf("oidc create details: %+v", out)
	}
	if out.Client.RedirectUris[0] != "https://hr.example.test/cb" {
		t.Fatalf("redirect uris: %+v", out.Client.RedirectUris)
	}

	sp := uuid.New()
	spData := []byte(`{"spId":"` + sp.String() + `","name":"Buddycom","entityId":"https://buddy.example.test","acsUrl":"https://buddy.example.test/acs",
		"nameIdFormat":"urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress","signResponse":true,"signAssertion":true,"disabled":false}`)
	out = toDual(idapp.DualRequest{ID: uuid.New(), Action: "saml.sp.update", Data: spData, Status: "pending"})
	if out.Sp == nil || out.Sp.Name != "Buddycom" || out.SpId == nil || *out.SpId != sp {
		t.Fatalf("saml update details: %+v", out)
	}

	key := uuid.New()
	out = toDual(idapp.DualRequest{ID: uuid.New(), Action: "saml.key.activate", Data: []byte(`{"keyId":"` + key.String() + `"}`), Status: "pending"})
	if out.KeyId == nil || *out.KeyId != key {
		t.Fatalf("key details: %+v", out)
	}

	out = toDual(idapp.DualRequest{ID: uuid.New(), Action: "people.totp_reset", Person: uuid.New(), PersonName: "水野 花子", Status: "pending"})
	if out.PersonName == nil || *out.PersonName != "水野 花子" {
		t.Fatalf("person name: %+v", out)
	}

	// 応答の JSON に、秘密を表す名前は出ない
	for _, d := range []api.DualRequest{toDual(idapp.DualRequest{Action: "oidc.client.create", Data: clientData}), toDual(idapp.DualRequest{Action: "saml.sp.create", Data: spData})} {
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{`"clientSecret"`, `"secret":`, `"privateKey"`, `"hash"`, "PRIVATE KEY"} {
			if strings.Contains(string(raw), bad) {
				t.Fatalf("response contains %q: %s", bad, raw)
			}
		}
	}
}

// 中身が読めないときも、一覧は返す（その部分だけ空）。
func TestDualDetailsBadDataIsTolerated(t *testing.T) {
	out := toDual(idapp.DualRequest{Action: "oidc.client.update", Data: []byte(`not json`), Status: "pending"})
	if out.Client != nil || out.ClientId != nil {
		t.Fatalf("bad data should leave details empty: %+v", out)
	}
}
