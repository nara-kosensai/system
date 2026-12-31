package main

import "testing"

func TestCheck(t *testing.T) {
	spec := []byte(`
paths:
  /a:
    parameters: []
    get: { x-authz: public }
    post: { x-authz: { action: pos:read } }
    head: { x-authz: { action: no:such } }
    put: {}
    delete: { x-authz: everyone }
    patch: { x-authz: { resource: id } }
`)
	probs, err := Check(spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 4 {
		t.Fatalf("%v", probs)
	}
}
