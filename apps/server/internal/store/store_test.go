package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kagami.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestSetupAndLogin(t *testing.T) {
	s, path := open(t)
	if !s.SetupRequired() {
		t.Fatal("最初は初期設定が必要")
	}
	admin, err := s.Setup("pithos", "password1")
	if err != nil || admin.Role != Admin {
		t.Fatalf("最初のユーザーは管理者: %+v %v", admin, err)
	}
	if _, err := s.Setup("other", "password1"); !errors.Is(err, ErrAlreadySetup) {
		t.Fatalf("初期設定は一度だけ: %v", err)
	}
	if _, err := s.Authenticate("PITHOS", "password1"); err != nil {
		t.Fatalf("名前は大文字小文字を区別しない: %v", err)
	}
	if _, err := s.Authenticate("pithos", "wrong-pass"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("パスワード違い: %v", err)
	}

	// 読み直しても残っている
	s2, err := Open(path)
	if err != nil || s2.SetupRequired() {
		t.Fatalf("ファイルに保存する: %v", err)
	}
}

func TestSessions(t *testing.T) {
	s, _ := open(t)
	u, _ := s.Setup("pithos", "password1")
	token, err := s.CreateSession(u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.SessionUser(token); !ok || got.ID != u.ID {
		t.Fatal("トークンからユーザーが分かる")
	}
	s.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, ok := s.SessionUser(token); ok {
		t.Fatal("期限切れのトークンは使えない")
	}
	s.now = time.Now
	if err := s.SetPassword(u.ID, "password2"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.SessionUser(token); ok {
		t.Fatal("パスワードを変えたらログインは切れる")
	}
}

func TestLastAdmin(t *testing.T) {
	s, _ := open(t)
	admin, _ := s.Setup("pithos", "password1")
	member, err := s.CreateUser("family", "password1", Member)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(admin.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("最後の管理者は消せない: %v", err)
	}
	if err := s.SetRole(admin.ID, Member); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("最後の管理者は降格できない: %v", err)
	}
	if err := s.SetRole(member.ID, Admin); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(admin.ID); err != nil {
		t.Fatalf("管理者がほかにいれば消せる: %v", err)
	}
}

func TestValidation(t *testing.T) {
	s, _ := open(t)
	for _, name := range []string{"", " pithos", "a/b", "abcdefghijabcdefghijabcdefghijabc"} {
		if _, err := s.Setup(name, "password1"); !errors.Is(err, ErrInvalidName) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := s.Setup("pithos", "short"); !errors.Is(err, ErrShortPassword) {
		t.Errorf("短いパスワード: %v", err)
	}
	s.Setup("pithos", "password1")
	if _, err := s.CreateUser("Pithos", "password1", Member); !errors.Is(err, ErrNameTaken) {
		t.Errorf("同じ名前: %v", err)
	}
}

func TestOwners(t *testing.T) {
	s, _ := open(t)
	u, _ := s.Setup("pithos", "password1")
	m, _ := s.CreateUser("family", "password1", Member)
	_ = s.SetReserveOwner(10, u.ID)
	_ = s.SetReserveOwner(11, m.ID)
	_ = s.SetRuleOwner(3, m.ID)
	_ = s.DeleteUser(m.ID)
	o := s.Owners()
	if o.Reserves["10"] != "pithos" || o.Reserves["11"] != "" || o.Rules["3"] != "" {
		t.Fatalf("作成者の名前（削除済みは空）: %+v", o)
	}
}
