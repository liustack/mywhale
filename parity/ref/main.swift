// The reference side of the parity bench: the scenes of parity/scene, drawn
// with the system's own controls. It reads a scene as JSON, opens one window
// without taking the keyboard, prints its number, and obeys the lines of its
// standard input until that closes, saying after each whether the window has
// the keyboard:
//
//	activate          take the keyboard
//	rest              give it up
//	focus <cell>      put the caret in a text field
//	select <cell>     select all its text
//	mark <cell>       compose 拼音 in it, as an input method does
//	hover <cell>      bring the mouse over it
//	press <cell>      and hold its button down there
//	leave             let go of it, away from everything
//	flip|open|close <cell>
//	pull <cell>       drag a list past its top by touchpad, hold, let go
//	scroll <cell> <y> scrolls a list to there, as the user does
//	over <cell> <y>   brings the mouse over a list's scroll bar, y down it
//	grab <cell> <y>   and presses there
//	drag <cell> <y>   goes on to there with the button down, over the same bar
//	drop              lets go
//	where <cell>      says how far a list is scrolled, in place of the keyboard
//	stretch           makes the window narrower and lower in steps, and back
//	edge              the same, by its corner with the mouse
//	zoom|full         as the green button does
//	tip <cell>        rests on a cell until its tooltip shows, and says after
//	                  how many ms, the number of its window, and where that is
//	                  from the pointer
//	untip             takes the tooltip away
//
// The mouse is events made here, for this window alone: the user's pointer
// stays where it is.
import AppKit
import SwiftUI
import UniformTypeIdentifiers

struct Cell: Decodable {
    var id: String, kind: String
    var x: CGFloat, y: CGFloat, w: CGFloat, h: CGFloat
    var text: String?, size: CGFloat?, weight: Int?, symbol: String?, state: String?, ink: String?
    var frame: NSRect { NSRect(x: x, y: y, width: w, height: h) }
}

struct Scene: Decodable {
    var name: String, w: CGFloat, h: CGFloat, cells: [Cell]
}

func option(_ name: String) -> String? {
    let a = CommandLine.arguments
    guard let i = a.firstIndex(of: "-" + name), i + 1 < a.count else { return nil }
    return a[i + 1]
}

let dark = option("theme") == "dark"
let swiftUI = option("via") == "swiftui"
// Quiet, the program can never take the keyboard, and -front has it draw as
// if it had: whoever uses the Mac types on undisturbed.
let quiet = CommandLine.arguments.contains("-quiet")
let front = CommandLine.arguments.contains("-front")
// The system's colors for a page of text.
let canvas = NSColor.textBackgroundColor
let ink = NSColor.labelColor

// What a pull past the top is: how far each step goes, and its phase (began,
// changed, ended). The gallery has the same.
let pull: [(Double, Int64)] = [(0, 1)] + Array(repeating: (12, 2), count: 20) + Array(repeating: (0, 2), count: 6) + [(0, 4)]

// The system's colors of the marks.
let inks: [String: NSColor] = ["red": .systemRed, "orange": .systemOrange, "green": .systemGreen, "blue": .systemBlue, "gray": .secondaryLabelColor, "label": .labelColor]

// Pretender and Posing make a window look as the one in front does, without
// it being that.
final class Pretender: NSApplication {
    override var isActive: Bool { front || super.isActive }
}

final class Posing: NSWindow {
    override var isKeyWindow: Bool { true }
    override var isMainWindow: Bool { true }
    @objc func hasKeyAppearance() -> Bool { true }
    @objc func hasMainAppearance() -> Bool { true }
    @objc func _hasActiveAppearance() -> Bool { true }
}

// Side is a sidebar with the rows of the scene: a count as it comes, and the
// chosen row.
struct Side: View {
    let rows: [Cell]
    @State var chosen: String?
    var body: some View {
        List(selection: $chosen) {
            ForEach(rows, id: \.id) { c in
                Label("收件箱", systemImage: c.symbol!).badge(Int(c.text ?? "") ?? 0)
            }
        }
        .listStyle(.sidebar)
        .scrollDisabled(true)
    }
}

func fontWeight(_ w: Int) -> NSFont.Weight { w >= 600 ? .semibold : w >= 500 ? .medium : .regular }

// Wheeled scrolls by the events it is handed: a scroll view as it comes
// scrolls in a thread of its own, by those of the window server alone.
final class Wheeled: NSScrollView {
    override func scrollWheel(with event: NSEvent) { super.scrollWheel(with: event) }
}

final class Board: NSView {
    override var isFlipped: Bool { true }

    // The page is painted here and not left to the window: in the dark a
    // window tints that color with the wallpaper.
    override func draw(_ dirty: NSRect) {
        canvas.setFill()
        dirty.fill()
    }
}

@MainActor final class Bench: NSObject {
    var views: [String: NSView] = [:]
    var over: NSView?
    var down = false
    var held = NSPoint.zero
    var popover: NSPopover?
    var sheet: NSWindow?

    // place sets v at its own size in the top left of the cell, or in the
    // middle of its height.
    func place(_ v: NSView, _ c: Cell, centered: Bool = true) -> NSView {
        if let k = v as? NSControl { k.sizeToFit() }
        let s = v.frame.size
        v.setFrameOrigin(NSPoint(x: c.x, y: centered ? c.y + ((c.h - s.height) / 2).rounded() : c.y))
        return v
    }

    func symbol(_ name: String, _ size: CGFloat, _ weight: Int) -> NSImage {
        NSImage(systemSymbolName: name, accessibilityDescription: nil)!
            .withSymbolConfiguration(.init(pointSize: size, weight: fontWeight(weight)))!
    }

    func build(_ c: Cell) -> NSView? {
        switch c.kind {
        case "text":
            let font = NSFont.systemFont(ofSize: c.size!, weight: fontWeight(c.weight!))
            if swiftUI {
                let v = NSHostingView(rootView: Text(c.text!).font(Font(font)).foregroundStyle(Color(nsColor: ink)).fixedSize())
                v.frame = NSRect(origin: c.frame.origin, size: v.fittingSize)
                return v
            }
            let l = NSTextField(labelWithString: c.text!)
            l.font = font
            l.textColor = ink
            let v = place(l, c, centered: false)
            v.frame.origin.x -= 2 // a label's own margin
            return v
        case "dot":
            let v = NSBox(frame: NSRect(x: c.x + (c.w - 8) / 2, y: c.y + (c.h - 8) / 2, width: 8, height: 8))
            (v.boxType, v.borderWidth, v.cornerRadius, v.fillColor) = (.custom, 0, 4, inks[c.ink!]!)
            return v
        case "spin":
            let p = NSProgressIndicator()
            p.style = .spinning
            p.controlSize = c.size! < 16 ? .mini : .small
            p.sizeToFit()
            p.setFrameOrigin(NSPoint(x: c.x + (c.w - p.frame.width) / 2, y: c.y + (c.h - p.frame.height) / 2))
            p.startAnimation(nil)
            return p
        case "sign", "layers":
            let color = inks[c.ink!]!
            let how: NSImage.SymbolConfiguration = switch c.state {
            case "palette": .init(paletteColors: [.white, color])
            case "multicolor": .preferringMulticolor()
            case "hierarchical": .init(hierarchicalColor: color)
            default: .init(pointSize: c.size!, weight: .regular)
            }
            let v = NSImageView(image: symbol(c.symbol!, c.size!, 400).withSymbolConfiguration(.init(pointSize: c.size!, weight: .regular).applying(how))!)
            v.contentTintColor = color
            v.imageScaling = .scaleNone
            v.frame = c.frame
            return v
        case "tile":
            // The icon leaves a margin around its square.
            let side = c.size! * 1024 / 824
            let v = NSImageView(image: NSWorkspace.shared.icon(for: UTType(c.text!)!))
            v.imageScaling = .scaleProportionallyUpOrDown
            v.frame = NSRect(x: c.x + (c.w - side) / 2, y: c.y + (c.h - side) / 2, width: side, height: side)
            return v
        case "grade":
            // As SwiftUI and AppKit draw them there, measured from controls.
            let (size, scale): (CGFloat, NSImage.SymbolScale) = switch c.state {
            case "push": (13, .large)
            case "chevron": (10, .medium)
            case "hero": (36, .medium)
            default: (13, .medium)
            }
            let v = NSImageView(image: NSImage(systemSymbolName: c.symbol!, accessibilityDescription: nil)!
                .withSymbolConfiguration(.init(pointSize: size, weight: fontWeight(c.weight!), scale: scale))!)
            v.contentTintColor = c.state == "chevron" || c.state == "hero" ? .tertiaryLabelColor : ink
            v.imageScaling = .scaleNone
            v.frame = c.frame
            return v
        case "symbol":
            let img = symbol(c.symbol!, c.size!, c.weight!)
            let v = NSImageView(image: img)
            v.contentTintColor = ink
            v.imageScaling = .scaleNone
            v.frame = c.frame
            return v
        case "button":
            let b = NSButton(title: c.text!, target: nil, action: nil)
            b.bezelStyle = .push
            let size = c.state?.hasPrefix("large") == true ? NSControl.ControlSize.large : c.state == "small" ? .small : .regular
            b.controlSize = size
            b.font = .systemFont(ofSize: NSFont.systemFontSize(for: size))
            switch c.state {
            case "prominent", "large-prominent": b.keyEquivalent = "\r"
            case "danger": b.hasDestructiveAction = true
            case "disabled": b.isEnabled = false
            case "prominent-disabled": (b.keyEquivalent, b.isEnabled) = ("\r", false)
            default: break
            }
            return place(b, c)
        case "corner":
            let v = NSBox(frame: c.frame)
            (v.boxType, v.borderWidth, v.cornerRadius, v.fillColor) = (.custom, 0, 0, NSColor(srgbRed: 1, green: 0, blue: 0, alpha: 1))
            v.autoresizingMask = [.minXMargin, .minYMargin] // keeps to the right and, as y goes down, to the bottom
            return v
        case "tool":
            let b = NSButton(image: symbol(c.text!, 17, 400), target: nil, action: nil)
            b.bezelStyle = .toolbar
            b.showsBorderOnlyWhileMouseInside = true
            b.toolTip = "展开左栏"
            return place(b, c)
        case "toggle":
            let t = NSSwitch()
            t.controlSize = .mini // what a grouped form has
            t.state = c.state == "on" ? .on : .off
            t.isEnabled = c.state != "disabled"
            return place(t, c)
        case "checkbox":
            let b = NSButton(checkboxWithTitle: c.text!, target: nil, action: nil)
            b.state = c.state == "off" ? .off : .on
            b.isEnabled = c.state != "disabled"
            return place(b, c)
        case "segmented":
            let s = NSSegmentedControl(labels: c.text!.components(separatedBy: "|"), trackingMode: .selectOne, target: nil, action: nil)
            s.selectedSegment = 0
            return place(s, c)
        case "popup":
            let p = NSPopUpButton()
            p.addItems(withTitles: c.text!.components(separatedBy: "|"))
            return place(p, c)
        case "slider":
            let s = NSSlider(value: 0.5, minValue: 0, maxValue: 1, target: nil, action: nil)
            s.setFrameSize(NSSize(width: 140, height: s.fittingSize.height))
            s.setFrameOrigin(NSPoint(x: c.x, y: c.y + ((c.h - s.frame.height) / 2).rounded()))
            return s
        case "progress":
            let p = NSProgressIndicator(frame: NSRect(x: c.x, y: c.y + 10, width: 140, height: 20))
            p.isIndeterminate = false
            p.maxValue = 1
            p.doubleValue = 0.5
            return p
        case "field":
            let f = NSTextField(string: c.state == "empty" ? "" : c.text!)
            f.placeholderString = c.text
            f.controlSize = .large
            f.frame = NSRect(x: c.x, y: c.y + ((c.h - f.fittingSize.height) / 2).rounded(), width: c.w, height: f.fittingSize.height)
            return f
        case "area":
            let s = NSTextView.scrollableTextView()
            s.frame = c.frame
            let t = s.documentView as! NSTextView
            t.font = .systemFont(ofSize: 13)
            t.string = c.state == "empty" ? "" : c.text!
            t.allowsUndo = true
            return s
        case "avatar":
            let v = NSImageView(image: NSWorkspace.shared.icon(forFile: "/System/Applications/\(c.symbol!).app"))
            v.imageScaling = .scaleProportionallyUpOrDown
            v.frame = c.frame
            return v
        case "popover", "sheet":
            let b = NSButton(title: "打开", target: nil, action: nil)
            b.bezelStyle = .push
            return place(b, c)
        case "scroll":
            let s = Wheeled(frame: c.frame)
            s.hasVerticalScroller = true
            s.drawsBackground = false
            let d = Board(frame: NSRect(x: 0, y: 0, width: c.w, height: 1200))
            for i in 0..<40 {
                let l = NSTextField(labelWithString: "第 \(i + 1) 行")
                l.textColor = ink
                l.setFrameOrigin(NSPoint(x: 8, y: CGFloat(i) * 30 + 7))
                l.sizeToFit()
                d.addSubview(l)
            }
            s.documentView = d
            return s
        default:
            return nil
        }
    }

    // editor returns the text view that edits the field or the area v.
    func editor(_ v: NSView?) -> NSTextView? {
        if let s = v as? NSScrollView { return s.documentView as? NSTextView }
        return (v as? NSTextField)?.currentEditor() as? NSTextView
    }

    // mouse queues an event of the mouse: a control that follows a press asks
    // the queue for what comes next.
    func mouse(_ type: NSEvent.EventType, _ at: NSPoint, _ window: NSWindow) {
        NSApp.postEvent(NSEvent.mouseEvent(with: type, location: at, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: type == .leftMouseUp ? 0 : 1)!, atStart: false)
    }

    // cross tells v and what is in it that the mouse came in, or left, as the
    // window server does of the real one.
    func cross(_ v: NSView, _ type: NSEvent.EventType, _ at: NSPoint, _ window: NSWindow) {
        for area in v.trackingAreas {
            guard let owner = area.owner as? NSObject, let e = NSEvent.enterExitEvent(with: type, location: at, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                windowNumber: window.windowNumber, context: nil, eventNumber: 0, trackingNumber: unsafeBitCast(area, to: Int.self), userData: nil) else { continue }
            // A scroll view's bars have an owner that is no view.
            let tell = type == .mouseEntered ? #selector(NSResponder.mouseEntered(with:)) : #selector(NSResponder.mouseExited(with:))
            if owner.responds(to: tell) { owner.perform(tell, with: e) }
        }
        for sub in v.subviews { cross(sub, type, at, window) }
    }

    // tips shows the tooltips of every view; it is AppKit's own.
    var tips: NSObject {
        (NSClassFromString("NSToolTipManager") as! NSObject.Type).perform(NSSelectorFromString("sharedToolTipManager")).takeUnretainedValue() as! NSObject
    }

    // tip tells it the pointer came to v, at at, and waits for the tooltip.
    func tip(_ v: NSView, _ at: NSPoint, _ window: NSWindow) -> String {
        guard let of = tips.perform(NSSelectorFromString("_toolTipsForView:"), with: v)?.takeUnretainedValue() else { return "no tooltip" }
        typealias Entered = @convention(c) (AnyObject, Selector, AnyObject, NSWindow, NSPoint) -> Void
        let entered = NSSelectorFromString("mouseEnteredToolTip:inWindow:pointInWindow:")
        window.allowsToolTipsWhenApplicationIsInactive = true
        let from = Date()
        unsafeBitCast(tips.method(for: entered), to: Entered.self)(tips, entered, of, window, at)
        while -from.timeIntervalSinceNow < 4 {
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.004))
            guard let panel = NSApp.windows.first(where: { $0.className.contains("ToolTip") && $0.isVisible }) else { continue }
            // AppKit shows it by the user's own pointer, wherever the event was.
            let took = -from.timeIntervalSinceNow * 1000, r = panel.frame, mouse = NSEvent.mouseLocation
            return "\(Int(took)) \(panel.windowNumber) \(r.minX - mouse.x) \(mouse.y - r.maxY) \(r.width) \(r.height)"
        }
        return "no tooltip"
    }

    // wheel has the touchpad's events, one a frame, reach the list. AppKit
    // minds the time in them: without it, it takes them for stale and drops
    // them.
    func wheel(_ list: NSScrollView, _ steps: [(Double, Int64)]) {
        for (i, (by, phase)) in steps.enumerated() {
            DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(16 * i)) {
                let e = CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1, wheel1: Int32(by), wheel2: 0, wheel3: 0)!
                e.setIntegerValueField(.scrollWheelEventIsContinuous, value: 1)
                e.setIntegerValueField(.scrollWheelEventScrollPhase, value: phase)
                e.setDoubleValueField(.scrollWheelEventPointDeltaAxis1, value: by)
                e.timestamp = clock_gettime_nsec_np(CLOCK_UPTIME_RAW)
                MainActor.assumeIsolated { list.scrollWheel(with: NSEvent(cgEvent: e)!) }
            }
        }
    }

    func obey(_ line: String, _ window: NSWindow, _ cells: [Cell]) {
        let words = line.split(separator: " ").map(String.init)
        guard let verb = words.first else { return }
        let id = words.count > 1 ? words[1] : "", v = views[id]
        func focus() {
            window.makeFirstResponder((v as? NSScrollView)?.documentView ?? v)
            if let e = editor(v) { e.setSelectedRange(NSRange(location: e.string.utf16.count, length: 0)) }
        }
        switch verb {
        case "activate":
            NSApp.activate(ignoringOtherApps: true)
            window.makeKeyAndOrderFront(nil)
        case "rest": NSApp.deactivate()
        case "focus": focus()
        case "select":
            focus()
            editor(v)?.selectAll(nil)
        case "mark":
            focus()
            editor(v)?.setMarkedText("ni hao", selectedRange: NSRange(location: 6, length: 0), replacementRange: NSRange(location: NSNotFound, length: 0))
        case "hover", "press":
            guard let v, let c = cells.first(where: { $0.id == id }) else { return }
            let at = NSPoint(x: c.x + 16, y: window.frame.height - c.y - c.h / 2)
            cross(v, .mouseEntered, at, window)
            over = v
            mouse(.mouseMoved, at, window)
            if verb == "press" {
                down = true
                mouse(.leftMouseDown, at, window)
            }
        case "pull":
            guard let list = v as? NSScrollView else { return }
            wheel(list, pull)
        case "scroll":
            guard let list = v as? NSScrollView, words.count > 2, let y = Double(words[2]) else { return }
            let by = (list.contentView.bounds.minY - y) / 10 // over ten frames, as a finger does
            // Without phases: lifted, the list would coast on.
            wheel(list, Array(repeating: (by, 0), count: 10))
        case "over", "grab", "drag":
            guard let list = v as? NSScrollView, list.verticalScroller != nil, let c = cells.first(where: { $0.id == id }), words.count > 2, let y = Double(words[2]) else { return }
            let at = NSPoint(x: c.x + c.w - 6, y: window.frame.height - c.y - y)
            switch verb {
            case "over":
                cross(list, .mouseEntered, at, window)
                over = list
                mouse(.mouseMoved, at, window)
            case "grab": mouse(.leftMouseDown, at, window)
            default: mouse(.leftMouseDragged, at, window)
            }
            held = at
        case "drop":
            mouse(.leftMouseUp, held, window)
        case "where":
            print((v as? NSScrollView)?.contentView.bounds.minY ?? 0)
            fflush(stdout)
            return
        case "stretch":
            let from = window.frame
            for i in 1...60 {
                DispatchQueue.main.asyncAfter(deadline: .now() + .microseconds(16_667 * i)) {
                    MainActor.assumeIsolated {
                        let by = CGFloat(i <= 30 ? i : 60 - i) * 4
                        window.setFrame(NSRect(x: from.minX, y: from.minY + by, width: from.width - by, height: from.height - by), display: true)
                    }
                }
            }
        case "edge":
            // Events tell where they are from the window's own corner, which moves.
            let from = NSPoint(x: window.frame.width - 1, y: 1), foot = window.frame.minY
            mouse(.leftMouseDown, from, window)
            for i in 1...60 {
                DispatchQueue.main.asyncAfter(deadline: .now() + .microseconds(16_667 * i)) {
                    MainActor.assumeIsolated {
                        let by = CGFloat(i <= 30 ? i : 60 - i) * 4
                        self.mouse(i == 60 ? .leftMouseUp : .leftMouseDragged, NSPoint(x: from.x - by, y: from.y + by - (window.frame.minY - foot)), window)
                    }
                }
            }
        case "zoom": window.performZoom(nil)
        case "full": window.toggleFullScreen(nil)
        case "tip":
            guard let v, let c = cells.first(where: { $0.id == id }) else { return }
            print(tip(v, NSPoint(x: c.x + 16, y: window.frame.height - c.y - c.h / 2), window))
            fflush(stdout)
            return
        case "untip":
            tips.perform(NSSelectorFromString("abortToolTip"))
        case "leave":
            let away = NSPoint(x: 4, y: window.frame.height - 44)
            if down {
                mouse(.leftMouseDragged, away, window)
                mouse(.leftMouseUp, away, window)
                down = false
            }
            if let over { cross(over, .mouseExited, away, window) }
            over = nil
        case "flip":
            // As a click does it, animation and all.
            (v as? NSSwitch)?.performClick(nil)
        case "open":
            guard let v, let c = cells.first(where: { $0.id == id }) else { return }
            let words = VStack(alignment: .leading, spacing: 8) {
                Text(c.text!).font(.system(size: 13, weight: .semibold))
                Text("它的对话和记忆都会删掉，收不回来。").font(.system(size: 13))
            }
            if c.kind == "popover" {
                let p = NSPopover()
                let inside = NSHostingController(rootView: words.padding(16).frame(width: 240))
                p.contentViewController = inside
                p.contentSize = inside.view.fittingSize // or it opens as tall as it guesses, away from the button
                p.animates = true
                p.show(relativeTo: v.bounds, of: v, preferredEdge: .maxY)
                popover = p
            } else {
                let s = NSWindow(contentViewController: NSHostingController(rootView: words.padding(24).frame(width: 320)))
                window.beginSheet(s)
                sheet = s
            }
        case "close":
            popover?.performClose(nil)
            if let sheet { window.endSheet(sheet) }
            sheet = nil
        default: break
        }
        print(window.isKeyWindow && NSApp.isActive ? "key" : "not key")
        fflush(stdout)
    }
}

// Whole is a window as the system lays one out: a sidebar of rows, a toolbar,
// a page of text and a field, with what mywhale's window holds.
struct Whole: View {
    @State var chosen: String? = "1.4 发版"
    @State var draft = ""
    var body: some View {
        NavigationSplitView {
            List(selection: $chosen) {
                Section("鲸鱼") {
                    ForEach(["小鲸", "1.4 发版", "东京之行", "练口语", "夜里的构建"], id: \.self) { name in
                        Label(name, systemImage: "person.crop.circle").badge(name == "小鲸" ? 2 : 0)
                    }
                }
                Section("例行任务") {
                    ForEach(["每天早上看一遍新闻", "周五写周报"], id: \.self) { Label($0, systemImage: "repeat") }
                }
            }
            .navigationSplitViewColumnWidth(264)
        } detail: {
            VStack(alignment: .leading) {
                Text("是，要改两个文件，再跑一次发布检查。改动在下面，你看过我再动。")
                Spacer()
                TextField("跟1.4 发版说", text: $draft).textFieldStyle(.roundedBorder).controlSize(.large)
            }
            .padding(20).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .navigationTitle("1.4 发版")
            .toolbar {
                Button("找", systemImage: "magnifyingglass") {}
                Button("文件", systemImage: "folder") {}
                Button("详情", systemImage: "sidebar.right") {}
            }
        }
    }
}

@MainActor func emphasize(_ v: NSView) {
    if let row = v as? NSTableRowView, front { row.isEmphasized = true }
    v.subviews.forEach(emphasize)
}

@MainActor func run() throws {
    let app = Pretender.shared
    app.setActivationPolicy(quiet ? .prohibited : .accessory)
    app.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
    let scene = try JSONDecoder().decode(Scene.self, from: Data(contentsOf: URL(fileURLWithPath: option("scene")!)))
    let at = (option("at") ?? "80,80").split(separator: ",").map { CGFloat(Double($0)!) }
    let window = (front ? Posing.self : NSWindow.self).init(contentRect: NSRect(x: 0, y: 0, width: scene.w, height: scene.h),
                          styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView], backing: .buffered, defer: false)
    window.titlebarAppearsTransparent = true
    window.titleVisibility = .hidden
    window.backgroundColor = canvas
    window.isReleasedWhenClosed = false
    window.collectionBehavior = .fullScreenPrimary // else a program without a Dock icon has none
    let board = Board(frame: NSRect(x: 0, y: 0, width: scene.w, height: scene.h))
    window.contentView = board
    if scene.name == "window" {
        let host = NSHostingController(rootView: Whole())
        host.sceneBridgingOptions = [.toolbars, .title]
        window.titlebarAppearsTransparent = false
        window.titleVisibility = .visible
        window.backgroundColor = .windowBackgroundColor
        window.toolbarStyle = .unified
        window.contentViewController = host
        window.setContentSize(NSSize(width: scene.w, height: scene.h))
    }
    let bench = Bench()
    let rows = scene.cells.filter { $0.kind == "side" }
    if let first = rows.first {
        let list = NSHostingView(rootView: Side(rows: rows, chosen: rows.first { $0.state == "chosen" }?.id))
        list.frame = NSRect(x: first.x, y: first.y - 10, width: first.w, height: CGFloat(rows.count) * first.h + 20)
        board.addSubview(list)
        // A row draws as chosen in front by what it is told, not by the window.
        // SwiftUI takes that back whenever it lays the row out again.
        Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { _ in MainActor.assumeIsolated { emphasize(list) } }
    }
    for c in scene.cells {
        if let v = bench.build(c) {
            board.addSubview(v)
            bench.views[c.id] = v
        }
    }
    window.makeFirstResponder(nil)
    // Positions are from the top left of the main screen, as Core Graphics has them.
    let top = NSScreen.screens[0].frame.maxY
    window.setFrameTopLeftPoint(NSPoint(x: at[0], y: top - at[1]))
    window.orderFrontRegardless()
    print("window \(window.windowNumber)")
    fflush(stdout)
    DispatchQueue.global().async {
        while let line = readLine() {
            DispatchQueue.main.async { MainActor.assumeIsolated { bench.obey(line, window, scene.cells) } }
        }
        exit(0)
    }
    app.run()
}

try MainActor.assumeIsolated { try run() }
