// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"strings"
	"sync"

	"orbit/internal/cocoa"
)

// The Jump List on macOS is the Dock menu (right-click Orbit's Dock icon while its window is open): the same
// tasks and up to 8 devices. A click runs the task in this process through OnJumpTask, the way a Jump List entry
// reaches the running Orbit with --task.

// OnJumpTask runs a Dock menu task (a --task name; set once at start-up).
var OnJumpTask func(task string)

var dock struct {
	sync.Mutex
	tasks map[int64]string // menu item tag → task
}

// SetJumpList rebuilds the Dock menu. Nothing is ever "removed by the user" on macOS.
func SetJumpList(tasks, devices []JumpItem) ([]string, error) {
	cocoa.Async(func() {
		m := cocoa.Send(cocoa.Send(cocoa.Send(cocoa.Class("NSMenu"), "alloc"), "initWithTitle:", cocoa.String("")), "autorelease")
		cocoa.Send(m, "setAutoenablesItems:", false)
		dockTarget.once.Do(func() { dockTarget.id = cocoa.Send(dockTargetClass(), "new") }) // kept for good: targets are weak
		target := dockTarget.id
		cocoa.SetDockMenu(m)
		dock.Lock()
		dock.tasks = map[int64]string{}
		tag := int64(1)
		add := func(it JumpItem) {
			task, ok := strings.CutPrefix(it.Args, "--task ")
			if !ok || it.Title == "" {
				return
			}
			mi := cocoa.Send(m, "addItemWithTitle:action:keyEquivalent:", cocoa.String(CleanDisplay(it.Title, 60)), cocoa.Sel("run:"), cocoa.String(""))
			cocoa.Send(mi, "setTarget:", target)
			cocoa.Send(mi, "setTag:", tag)
			cocoa.Send(mi, "setToolTip:", cocoa.String(CleanDisplay(it.Desc, 120)))
			dock.tasks[tag] = task
			tag++
		}
		for _, it := range devices {
			add(it)
		}
		if len(devices) > 0 {
			cocoa.Send(m, "addItem:", cocoa.Send(cocoa.Class("NSMenuItem"), "separatorItem"))
		}
		for _, it := range tasks {
			if !strings.HasSuffix(it.Args, " open") { // the Dock icon itself opens the window
				add(it)
			}
		}
		dock.Unlock()
	})
	return nil, nil
}

// ClearJumpList empties the Dock menu.
func ClearJumpList() error {
	cocoa.Async(func() { cocoa.SetDockMenu(0) })
	return nil
}

var dockTarget struct {
	once sync.Once
	id   ID
}

func dockTargetClass() ID {
	return cocoa.Define("OrbitDockTarget", "NSObject", nil,
		cocoa.Method{Sel: "run:", Fn: func(self ID, _ cocoa.SEL, sender ID) {
			defer cocoa.Recover("dock menu")
			dock.Lock()
			task := dock.tasks[cocoa.Get[int64](sender, "tag")]
			dock.Unlock()
			if f := OnJumpTask; f != nil && task != "" {
				go f(task)
			}
		}},
	)
}
