package store

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFolders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kagami.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Folders(); got == nil {
		t.Fatal("フォルダがなくても空の一覧（JSON の []）を返す")
	}
	a, err := s.CreateFolder("  アニメ ")
	if err != nil || a.Name != "アニメ" {
		t.Fatalf("前後の空白を除いて作る: %+v %v", a, err)
	}
	for _, bad := range []string{"", "  ", "a\nb", strings.Repeat("あ", MaxFolderNameLen+1)} {
		if _, err := s.CreateFolder(bad); !errors.Is(err, ErrInvalidFolderName) {
			t.Fatalf("使えない名前 %q: %v", bad, err)
		}
	}
	if _, err := s.CreateFolder("アニメ"); !errors.Is(err, ErrFolderNameTaken) {
		t.Fatalf("同じ名前は作れない: %v", err)
	}
	b, _ := s.CreateFolder("News")
	if _, err := s.RenameFolder(b.ID, "アニメ"); !errors.Is(err, ErrFolderNameTaken) {
		t.Fatalf("ほかのフォルダと同じ名前には変えられない: %v", err)
	}
	if _, err := s.RenameFolder(b.ID, "news"); err != nil {
		t.Fatalf("自分の名前の大文字・小文字は変えられる: %v", err)
	}

	if err := s.SetRecordedFolder(1, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRecordedFolder(2, "nope"); !errors.Is(err, ErrFolderNotFound) {
		t.Fatalf("ないフォルダには入れられない: %v", err)
	}
	// ルールの指定は、名前で探して（大文字・小文字は区別しない）なければ作る
	_ = s.SetRuleFolder(10, &RuleFolder{})
	_ = s.SetRuleFolder(11, &RuleFolder{})
	if err := s.FileRecordedByRule(2, 10, "NEWS"); err != nil {
		t.Fatal(err)
	}
	if err := s.FileRecordedByRule(3, 11, "ドラマ"); err != nil {
		t.Fatal(err)
	}
	if err := s.FileRecordedByRule(1, 11, "ドラマ"); err != nil {
		t.Fatal(err)
	}
	if err := s.FileRecordedByRule(7, 99, "ドラマ"); err != nil || s.HasRecordedFolder(7) {
		t.Fatalf("指定のないルールの録画は入れない: %v", err)
	}
	s, _ = Open(path)
	got := s.RecordedFolders()
	if got["1"] != a.ID || got["2"] != b.ID || got["3"] == "" || len(s.Folders()) != 3 {
		t.Fatalf("決まっている録画は変えず、名前のフォルダに入れる: %v %+v", got, s.Folders())
	}

	// ルールのフォルダは名前を変えても同じフォルダに入れる
	if !s.RuleFolderLinked(10) {
		t.Fatal("一度入れたらルールのフォルダが決まる")
	}
	_, _ = s.RenameFolder(b.ID, "報道")
	if err := s.FileRecordedByRule(4, 10, ""); err != nil || s.RecordedFolders()["4"] != b.ID {
		t.Fatalf("名前を変えたフォルダに入れる: %v %v", err, s.RecordedFolders())
	}

	// 手で出した録画は、ルールで入れ直さない
	_ = s.SetRecordedFolder(2, "")
	_ = s.FileRecordedByRule(2, 10, "news")
	if _, ok := s.RecordedFolders()["2"]; ok || !s.HasRecordedFolder(2) {
		t.Fatalf("出した録画は入れ直さない: %v", s.RecordedFolders())
	}
	if !slices.Contains(s.KnownRecorded(), 2) {
		t.Fatal("フォルダの記録も片付けの対象にする")
	}

	// フォルダを消すと、中の録画はどのフォルダにも入っていない状態に戻る
	if err := s.DeleteFolder(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.RecordedFolders()["1"]; ok {
		t.Fatalf("消したフォルダの録画: %v", s.RecordedFolders())
	}
	if _ = s.FileRecordedByRule(1, 11, "ドラマ"); s.RecordedFolders()["1"] != "" {
		t.Fatalf("消したフォルダの録画は、ルールで入れ直さない: %v", s.RecordedFolders())
	}
	if err := s.ForgetRecorded(3); err != nil || s.HasRecordedFolder(3) {
		t.Fatalf("消えた録画のフォルダの記録も消す: %v", err)
	}
}

func TestRuleFolders(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "kagami.json"))
	if err := s.SetRuleFolder(1, &RuleFolder{Name: " ドラマ "}); err != nil {
		t.Fatal(err)
	}
	_ = s.SetRuleFolder(2, &RuleFolder{})
	if err := s.SetRuleFolder(3, &RuleFolder{Name: "a\nb"}); !errors.Is(err, ErrInvalidFolderName) {
		t.Fatalf("使えない名前: %v", err)
	}
	got := s.RuleFolders()
	if got["1"].Name != "ドラマ" || got["2"].Name != "" || len(got) != 2 {
		t.Fatalf("ルールのフォルダ: %+v", got)
	}
	_ = s.SetRuleFolder(1, nil)
	if _, ok := s.RuleFolders()["1"]; ok {
		t.Fatal("指定を外す")
	}
}
