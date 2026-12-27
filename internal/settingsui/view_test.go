package settingsui

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"dailytools/internal/appdata"
	"dailytools/internal/donutui"
	"dailytools/internal/updater"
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
	var (
		mu      sync.Mutex
		pending []func()
	)
	drain := func() {
		mu.Lock()
		batch := pending
		pending = nil
		mu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}

	app := New(mgr, donutApp, Hooks{
		Version: "0.1.0",
		Updater: func(fn func()) {
			mu.Lock()
			pending = append(pending, fn)
			mu.Unlock()
		},
		OpenDir: func(title, defaultPath string, done func(string)) {
			done(dstDir)
		},
		OpenInExplorer: func(string) {},
		OpenURL:        func(string) {},
		OnMigrated: func(rep appdata.MigrateReport) {
			migrated = rep.ToDir == dstDir && rep.MovedVault
		},
		CheckUpdate: func(ctx context.Context, currentVersion string) (updater.ReleaseInfo, error) {
			return updater.ReleaseInfo{
				CurrentVersion: currentVersion,
				LatestVersion:  "0.2.0",
				TagName:        "v0.2.0",
				HasUpdate:      true,
				ReleaseURL:     "https://github.com/txysyc/Daliy-Tools/releases/tag/v0.2.0",
				Notes:          "- 测试新版本说明",
				AssetName:      updater.PreferredAssetName,
				AssetSize:      17 * 1024 * 1024,
			}, nil
		},
	})

	tt := ui.NewTester(app.View, 852, 740)
	if !tt.HasText("应用更新") || !tt.HasText("数据目录与迁移") || !tt.HasText("离线 GeoIP 数据库") || !tt.HasText("Xray 内核（可选）") || !tt.HasText("一键下载 Xray") {
		t.Fatal("missing expected settings sections", tt.Texts())
	}
	snap(t, tt, "settings")

	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		tt.Advance(20 * time.Millisecond)
		if tt.HasText("下载新版本") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("下载新版本") {
		t.Fatalf("expected download update button, texts=%v", tt.Texts())
	}
	snap(t, tt, "settings-update")

	if err := tt.Click("迁移数据目录"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drain()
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
