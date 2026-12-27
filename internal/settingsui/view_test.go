package settingsui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dailytools/internal/appdata"
	"dailytools/internal/donutui"
	"github.com/egoist/mygo/ui"
)

func snap(t *testing.T, tt *ui.Tester, name string) {
	if dir := os.Getenv("DAILY_PREVIEW"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func assertClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("owned writes: %v", ow)
	}
}

func TestSettingsViewAndMigrate(t *testing.T) {
	root := t.TempDir()
	defDir := filepath.Join(root, "default")
	dstDir := filepath.Join(root, "moved")
	if err := os.MkdirAll(defDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defDir, appdata.VaultFileName), []byte("cipher-demo"), 0o600); err != nil {
		t.Fatal(err)
	}

	mgr := appdata.NewManager(defDir)
	donutApp := donutui.New(nil, func() time.Time { return time.Unix(1000, 0) })
	migrated := false
	app := New(mgr, donutApp, Hooks{
		OpenDir: func(title, defaultPath string, done func(string)) {
			done(dstDir)
		},
		OpenInExplorer: func(string) {},
		OnMigrated: func(rep appdata.MigrateReport) {
			migrated = rep.ToDir == dstDir && rep.MovedVault
		},
	})

	tt := ui.NewTester(app.View, 852, 740)
	if !tt.HasText("数据目录与迁移") || !tt.HasText("离线 GeoIP 数据库") || !tt.HasText("Xray 内核（可选）") || !tt.HasText("一键下载 Xray") {
		t.Fatal("missing expected settings sections", tt.Texts())
	}
	snap(t, tt, "settings")

	if err := tt.Click("迁移数据目录"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(20 * time.Millisecond)
		if migrated {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !migrated {
		t.Fatal("expected migration callback to fire")
	}
	if !tt.HasText("自定义目录") {
		t.Fatalf("expected custom directory pill after migration, texts=%v", tt.Texts())
	}
	assertClean(t, tt)
}
