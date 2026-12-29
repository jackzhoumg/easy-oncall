package oidc

import "testing"

func TestClaimNamesAcceptsStringOrArrayAndIgnoresCommaSplit(t *testing.T) {
	got := ClaimNames(map[string]any{
		"roles": []any{" Admin ", "member", 12, "Admin"},
	}, "roles")
	if len(got) != 2 || got[0] != "Admin" || got[1] != "member" {
		t.Fatalf("array names = %#v", got)
	}

	got = ClaimNames(map[string]any{"roles": "A,B"}, "roles")
	if len(got) != 1 || got[0] != "A,B" {
		t.Fatalf("comma string must stay one name, got %#v", got)
	}
}

func TestMapRolePrefersAdminAndMatchesPresetNames(t *testing.T) {
	role, ok := MapRole([]string{"Viewer", "Admin"})
	if !ok || role != "admin" {
		t.Fatalf("Admin preset must map to admin, got %q ok=%v", role, ok)
	}
	role, ok = MapRole([]string{"Responder"})
	if !ok || role != "member" {
		t.Fatalf("Responder preset must map to member, got %q ok=%v", role, ok)
	}
	_, ok = MapRole([]string{"ops"})
	if ok {
		t.Fatal("unknown role names must not match")
	}
}

func TestMatchConfigRequiresEmailOrUsernameAndPhone(t *testing.T) {
	if err := ValidateMatchFields("email", "", ""); err != nil {
		t.Fatalf("email mapping should be enough: %v", err)
	}
	if err := ValidateMatchFields("", "preferred_username", "phone_number"); err != nil {
		t.Fatalf("username and phone together should be enough: %v", err)
	}
	if err := ValidateMatchFields("", "preferred_username", ""); err == nil {
		t.Fatal("username without email or phone must be rejected")
	}
}
