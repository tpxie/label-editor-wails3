package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const (
	defaultWindowWidth  = 1440
	defaultWindowHeight = 900
	minWindowWidth      = 960
	minWindowHeight     = 640
)

// savedWindowState 持久化到 data/window-state.json 的窗口状态。
type savedWindowState struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised"`
}

func clampWindowInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func loadWindowState(path string) (savedWindowState, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return savedWindowState{}, false
	}
	var st savedWindowState
	if err := json.Unmarshal(data, &st); err != nil {
		return savedWindowState{}, false
	}
	if st.Width <= 0 || st.Height <= 0 {
		return savedWindowState{}, false
	}
	return st, true
}

func saveWindowState(path string, st savedWindowState) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func rectIntersectionArea(a, b application.Rect) int64 {
	x1 := a.X
	if b.X > x1 {
		x1 = b.X
	}
	y1 := a.Y
	if b.Y > y1 {
		y1 = b.Y
	}
	x2 := a.X + a.Width
	if b.X+b.Width < x2 {
		x2 = b.X + b.Width
	}
	y2 := a.Y + a.Height
	if b.Y+b.Height < y2 {
		y2 = b.Y + b.Height
	}
	if x2 <= x1 || y2 <= y1 {
		return 0
	}
	return int64(x2-x1) * int64(y2-y1)
}

// resolveInitialWindowState 校验并钳制保存的窗口位置/尺寸，保证窗口位于可见屏幕内。
// 返回修正后的状态与初始定位方式（无历史记录时居中，否则按保存的坐标定位）。
func resolveInitialWindowState(saved savedWindowState, hasSaved bool, screens []*application.Screen) (savedWindowState, application.WindowStartPosition) {
	var primary *application.Screen
	for _, sc := range screens {
		if sc == nil {
			continue
		}
		if sc.IsPrimary {
			primary = sc
			break
		}
	}
	if primary == nil && len(screens) > 0 {
		for _, sc := range screens {
			if sc != nil {
				primary = sc
				break
			}
		}
	}

	if !hasSaved || saved.Width <= 0 || saved.Height <= 0 {
		st := savedWindowState{Width: defaultWindowWidth, Height: defaultWindowHeight}
		if primary != nil && primary.WorkArea.Width > 0 && primary.WorkArea.Height > 0 {
			wa := primary.WorkArea
			if st.Width > wa.Width {
				st.Width = wa.Width
			}
			if st.Height > wa.Height {
				st.Height = wa.Height
			}
			if st.Width < minWindowWidth && wa.Width >= minWindowWidth {
				st.Width = minWindowWidth
			}
			if st.Height < minWindowHeight && wa.Height >= minWindowHeight {
				st.Height = minWindowHeight
			}
			st.X = wa.X + (wa.Width-st.Width)/2
			st.Y = wa.Y + (wa.Height-st.Height)/2
		}
		return st, application.WindowCentered
	}

	w := clampWindowInt(saved.Width, minWindowWidth, 100000)
	h := clampWindowInt(saved.Height, minWindowHeight, 100000)
	out := savedWindowState{X: saved.X, Y: saved.Y, Width: w, Height: h, Maximised: saved.Maximised}

	if len(screens) == 0 || primary == nil {
		return out, application.WindowXY
	}

	savedRect := application.Rect{X: saved.X, Y: saved.Y, Width: w, Height: h}
	var target *application.Screen
	var bestArea int64
	for _, sc := range screens {
		if sc == nil || sc.WorkArea.Width <= 0 || sc.WorkArea.Height <= 0 {
			continue
		}
		area := rectIntersectionArea(savedRect, sc.WorkArea)
		if area > bestArea {
			bestArea = area
			target = sc
		}
	}
	hadIntersection := target != nil
	if target == nil {
		target = primary
	}
	wa := target.WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		return out, application.WindowXY
	}
	if out.Width > wa.Width {
		out.Width = wa.Width
	}
	if out.Height > wa.Height {
		out.Height = wa.Height
	}
	if out.Width < minWindowWidth && wa.Width >= minWindowWidth {
		out.Width = minWindowWidth
	}
	if out.Height < minWindowHeight && wa.Height >= minWindowHeight {
		out.Height = minWindowHeight
	}
	if out.Width > wa.Width {
		out.Width = wa.Width
	}
	if out.Height > wa.Height {
		out.Height = wa.Height
	}
	if hadIntersection {
		maxX := wa.X + wa.Width - out.Width
		maxY := wa.Y + wa.Height - out.Height
		out.X = clampWindowInt(saved.X, wa.X, maxX)
		out.Y = clampWindowInt(saved.Y, wa.Y, maxY)
	} else {
		out.X = wa.X + (wa.Width-out.Width)/2
		out.Y = wa.Y + (wa.Height-out.Height)/2
	}
	return out, application.WindowXY
}

// windowStateKeeper 记住窗口正常状态下的位置/尺寸以及最大化标记。
// 最大化时不会覆盖此前正常窗口的 bounds，保证还原时回到原来的大小与位置。
type windowStateKeeper struct {
	path   string
	mu     sync.Mutex
	saveMu sync.Mutex
	state  savedWindowState
	timer  *time.Timer
}

func newWindowStateKeeper(path string, initial savedWindowState) *windowStateKeeper {
	return &windowStateKeeper{path: path, state: initial}
}

func (k *windowStateKeeper) current() savedWindowState {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.state
}

func (k *windowStateKeeper) save(st savedWindowState) {
	k.saveMu.Lock()
	defer k.saveMu.Unlock()
	if err := saveWindowState(k.path, st); err != nil {
		log.Printf("[window] 保存窗口状态失败: %v", err)
	}
}

func (k *windowStateKeeper) scheduleSaveLocked() {
	if k.timer != nil {
		k.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(200*time.Millisecond, func() {
		k.mu.Lock()
		if k.timer != timer {
			// 已有更新的事件重新调度了保存，本次定时器作废。
			k.mu.Unlock()
			return
		}
		k.timer = nil
		st := k.state
		k.mu.Unlock()
		k.save(st)
	})
	k.timer = timer
}

func (k *windowStateKeeper) persistNow() {
	k.mu.Lock()
	if k.timer != nil {
		k.timer.Stop()
		k.timer = nil
	}
	st := k.state
	k.mu.Unlock()
	k.save(st)
}

// observe 根据窗口当前状态更新内存状态。最大化时只记录标记，不改写正常 bounds。
func (k *windowStateKeeper) observe(bounds application.Rect, maximised, minimised bool) {
	if minimised {
		return
	}
	k.mu.Lock()
	if maximised {
		k.state.Maximised = true
		k.scheduleSaveLocked()
		k.mu.Unlock()
		return
	}
	if bounds.Width > 0 && bounds.Height > 0 {
		k.state.X = bounds.X
		k.state.Y = bounds.Y
		k.state.Width = bounds.Width
		k.state.Height = bounds.Height
	}
	k.state.Maximised = false
	k.scheduleSaveLocked()
	k.mu.Unlock()
}

func (k *windowStateKeeper) captureWindow(win *application.WebviewWindow) {
	if win == nil {
		return
	}
	// 在主线程一次快照最小化/最大化状态与 bounds，避免多个事件交错读到不一致的中间状态。
	var (
		minimised bool
		maximised bool
		bounds    application.Rect
	)
	application.InvokeSync(func() {
		minimised = win.IsMinimised()
		if minimised {
			return
		}
		maximised = win.IsMaximised()
		if !maximised {
			bounds = win.Bounds()
		}
	})
	k.observe(bounds, maximised, minimised)
}

// attachWindowStatePersistence 注册窗口事件：移动/缩放/还原时更新状态，最大化标记单独记录，
// 关闭前同步保存；若上次退出时为最大化，在窗口显示后自动最大化。
func attachWindowStatePersistence(win *application.WebviewWindow, keeper *windowStateKeeper, initial savedWindowState, hasSaved bool) {
	if win == nil || keeper == nil {
		return
	}
	capture := func(*application.WindowEvent) {
		keeper.captureWindow(win)
	}
	win.RegisterHook(events.Common.WindowDidMove, capture)
	win.RegisterHook(events.Common.WindowDidResize, capture)
	win.RegisterHook(events.Common.WindowRestore, capture)
	win.RegisterHook(events.Common.WindowUnMaximise, capture)
	win.RegisterHook(events.Common.WindowMaximise, func(*application.WindowEvent) {
		keeper.mu.Lock()
		keeper.state.Maximised = true
		keeper.scheduleSaveLocked()
		keeper.mu.Unlock()
	})
	win.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		keeper.captureWindow(win)
		keeper.persistNow()
	})

	var showOnce sync.Once
	win.RegisterHook(events.Common.WindowShow, func(*application.WindowEvent) {
		showOnce.Do(func() {
			if hasSaved && initial.X == 0 && initial.Y == 0 {
				// Wails 在 Windows 上把 (0,0) 当作 CW_USEDEFAULT，这里显式修正为保存的坐标。
				win.SetBounds(application.Rect{X: initial.X, Y: initial.Y, Width: initial.Width, Height: initial.Height})
			}
			if initial.Maximised {
				win.Maximise()
			}
		})
	})
}
