package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestWindowStateLoadSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "window-state.json")

	if _, ok := loadWindowState(path); ok {
		t.Fatal("不存在的文件不应加载出状态")
	}

	want := savedWindowState{X: 120, Y: 80, Width: 1280, Height: 800, Maximised: true}
	if err := saveWindowState(path, want); err != nil {
		t.Fatalf("保存窗口状态失败: %v", err)
	}
	got, ok := loadWindowState(path)
	if !ok {
		t.Fatal("保存后的状态应能加载")
	}
	if got != want {
		t.Fatalf("加载状态 = %+v，期望 %+v", got, want)
	}

	if err := os.WriteFile(path, []byte("{bad json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadWindowState(path); ok {
		t.Fatal("非法 JSON 不应加载出状态")
	}

	if err := os.WriteFile(path, []byte(`{"x":10,"y":20,"width":0,"height":800}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadWindowState(path); ok {
		t.Fatal("宽高非正数不应加载出状态")
	}
}

func TestRectIntersectionArea(t *testing.T) {
	a := application.Rect{X: 0, Y: 0, Width: 100, Height: 100}
	cases := []struct {
		name string
		b    application.Rect
		want int64
	}{
		{"完全重合", a, 10000},
		{"部分重合", application.Rect{X: 50, Y: 50, Width: 100, Height: 100}, 2500},
		{"包含", application.Rect{X: 10, Y: 10, Width: 20, Height: 20}, 400},
		{"无重合", application.Rect{X: 200, Y: 200, Width: 100, Height: 100}, 0},
		{"仅边缘接触", application.Rect{X: 100, Y: 0, Width: 100, Height: 100}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rectIntersectionArea(a, tc.b); got != tc.want {
				t.Fatalf("rectIntersectionArea = %d，期望 %d", got, tc.want)
			}
		})
	}
}

func testScreens() []*application.Screen {
	return []*application.Screen{
		{
			ID:        "primary",
			IsPrimary: true,
			WorkArea:  application.Rect{X: 0, Y: 0, Width: 1920, Height: 1040},
		},
		{
			ID:       "secondary",
			WorkArea: application.Rect{X: 1920, Y: 0, Width: 1280, Height: 984},
		},
	}
}

func TestResolveInitialWindowState_NoSaved(t *testing.T) {
	got, pos := resolveInitialWindowState(savedWindowState{}, false, testScreens())
	if pos != application.WindowCentered {
		t.Fatalf("无历史记录时应居中，得到定位方式 %v", pos)
	}
	want := savedWindowState{X: 240, Y: 70, Width: 1440, Height: 900}
	if got != want {
		t.Fatalf("无历史记录状态 = %+v，期望 %+v", got, want)
	}
}

func TestResolveInitialWindowState_Saved(t *testing.T) {
	cases := []struct {
		name     string
		saved    savedWindowState
		hasSaved bool
		screens  []*application.Screen
		want     savedWindowState
		wantPos  application.WindowStartPosition
	}{
		{
			name:     "有效位置尺寸原样保留",
			saved:    savedWindowState{X: 100, Y: 120, Width: 1200, Height: 800},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 100, Y: 120, Width: 1200, Height: 800},
			wantPos:  application.WindowXY,
		},
		{
			name:     "过小尺寸钳制到最小值",
			saved:    savedWindowState{X: 100, Y: 100, Width: 500, Height: 400},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 100, Y: 100, Width: minWindowWidth, Height: minWindowHeight},
			wantPos:  application.WindowXY,
		},
		{
			name:     "完全离屏时回到主屏居中",
			saved:    savedWindowState{X: 5000, Y: 5000, Width: 1200, Height: 800},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 360, Y: 120, Width: 1200, Height: 800},
			wantPos:  application.WindowXY,
		},
		{
			name:     "部分超出屏幕左侧时钳制进可用区",
			saved:    savedWindowState{X: -300, Y: 100, Width: 1200, Height: 800},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 0, Y: 100, Width: 1200, Height: 800},
			wantPos:  application.WindowXY,
		},
		{
			name:     "在副屏上时保持在副屏并钳制",
			saved:    savedWindowState{X: 1950, Y: 80, Width: 1200, Height: 800},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 1950, Y: 80, Width: 1200, Height: 800},
			wantPos:  application.WindowXY,
		},
		{
			name:     "副屏越界时钳制到副屏右下角",
			saved:    savedWindowState{X: 2300, Y: 500, Width: 1200, Height: 800},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 2000, Y: 184, Width: 1200, Height: 800},
			wantPos:  application.WindowXY,
		},
		{
			name:     "尺寸超过屏幕时收缩到可用区",
			saved:    savedWindowState{X: 10, Y: 20, Width: 3000, Height: 2000},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 0, Y: 0, Width: 1920, Height: 1040},
			wantPos:  application.WindowXY,
		},
		{
			name:     "最大化标记保留",
			saved:    savedWindowState{X: 100, Y: 120, Width: 1200, Height: 800, Maximised: true},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 100, Y: 120, Width: 1200, Height: 800, Maximised: true},
			wantPos:  application.WindowXY,
		},
		{
			name:     "无屏幕信息时仅钳制尺寸",
			saved:    savedWindowState{X: -50, Y: 30, Width: 500, Height: 200000},
			hasSaved: true,
			screens:  nil,
			want:     savedWindowState{X: -50, Y: 30, Width: minWindowWidth, Height: 100000},
			wantPos:  application.WindowXY,
		},
		{
			name:     "屏幕小于最小尺寸时不超过屏幕",
			saved:    savedWindowState{X: 0, Y: 0, Width: 1000, Height: 700},
			hasSaved: true,
			screens: []*application.Screen{{
				IsPrimary: true,
				WorkArea:  application.Rect{X: 0, Y: 0, Width: 800, Height: 600},
			}},
			want:    savedWindowState{X: 0, Y: 0, Width: 800, Height: 600},
			wantPos: application.WindowXY,
		},
		{
			name:     "保存的宽高无效时按默认居中",
			saved:    savedWindowState{X: 10, Y: 10, Width: 0, Height: 0},
			hasSaved: true,
			screens:  testScreens(),
			want:     savedWindowState{X: 240, Y: 70, Width: 1440, Height: 900},
			wantPos:  application.WindowCentered,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, pos := resolveInitialWindowState(tc.saved, tc.hasSaved, tc.screens)
			if got != tc.want {
				t.Fatalf("状态 = %+v，期望 %+v", got, tc.want)
			}
			if pos != tc.wantPos {
				t.Fatalf("定位方式 = %v，期望 %v", pos, tc.wantPos)
			}
		})
	}
}

func TestWindowStateKeeperObserve(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-state.json")
	initial := savedWindowState{X: 100, Y: 120, Width: 1200, Height: 800}
	k := newWindowStateKeeper(path, initial)

	// 正常移动/缩放：更新正常 bounds。
	k.observe(application.Rect{X: 150, Y: 160, Width: 1280, Height: 860}, false, false)
	want := savedWindowState{X: 150, Y: 160, Width: 1280, Height: 860}
	if got := k.current(); got != want {
		t.Fatalf("正常状态 = %+v，期望 %+v", got, want)
	}

	// 最大化：只记录标记，不覆盖正常 bounds。
	k.observe(application.Rect{X: 0, Y: 0, Width: 1920, Height: 1040}, true, false)
	want.Maximised = true
	if got := k.current(); got != want {
		t.Fatalf("最大化后状态 = %+v，期望 %+v", got, want)
	}

	// 最小化：忽略。
	k.observe(application.Rect{X: -32000, Y: -32000, Width: 160, Height: 28}, false, true)
	if got := k.current(); got != want {
		t.Fatalf("最小化不应改变状态，得到 %+v，期望 %+v", got, want)
	}

	// 还原：清除最大化标记并更新 bounds。
	k.observe(application.Rect{X: 200, Y: 180, Width: 1180, Height: 760}, false, false)
	want = savedWindowState{X: 200, Y: 180, Width: 1180, Height: 760}
	if got := k.current(); got != want {
		t.Fatalf("还原后状态 = %+v，期望 %+v", got, want)
	}

	k.persistNow()
	got, ok := loadWindowState(path)
	if !ok {
		t.Fatal("persistNow 后应写入状态文件")
	}
	if got != want {
		t.Fatalf("落盘状态 = %+v，期望 %+v", got, want)
	}
}

func TestWindowStateKeeperDebouncedSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-state.json")
	k := newWindowStateKeeper(path, savedWindowState{Width: 1000, Height: 700})
	k.observe(application.Rect{X: 10, Y: 20, Width: 1100, Height: 750}, false, false)

	want := savedWindowState{X: 10, Y: 20, Width: 1100, Height: 750}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got, ok := loadWindowState(path); ok && got == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("防抖保存未在预期时间内写入状态文件")
}
