// Drives one program's window from outside, as a user would, and
// photographs it. Keys go to that process alone, never to whatever is in front.
// The mouse is the user's, and is put back where it was.
//
// What works while the window is behind others, and disturbs nobody:
//
//	drive windows <pid>                   its windows: number, frame, title
//	drive tree    <pid>                   what a screen reader finds: role, name, value, place in the window
//	drive find    <pid> <name>            the same, only what holds this name
//	drive press   <pid> <name>            as a screen reader does, -n takes the nth of that name (from 1)
//	drive set     <pid> <name> <text>     gives a text field this text
//	drive focus   <pid> <name>            moves the focus there, as leaving a field makes it count
//	drive menu    <pid> <menu> <item>     chooses from the menu bar, or lists it
//	drive size    <pid> <w> <h>
//	drive shot    <pid> <file>
//
// What is done with a real mouse and keyboard needs the window in front. It
// is brought there once the user has left the Mac alone for a few seconds,
// since what they type goes there from then on:
//
//	drive raise   <pid>
//	drive click   <pid> <x> <y> | <name>  -n as above, -right, -double, -hold <s>
//	drive hover   <pid> <x> <y> | <name>  for a second, or -hold <s>
//	drive drag    <pid> <x> <y> <x> <y>
//	drive scroll  <pid> <x> <y> <by>      in points, up is positive, -steps <n> splits it
//	drive key     <pid> <keys>            cmd+shift+i, return, esc, down, 1
//	drive paste   <pid> <text>            through the pasteboard, which is put back afterwards
//
// Places are in points from the top left of the window. The window is the
// frontmost of the program, -window <part of title> takes another.
//
// It needs the permissions to control the Mac and to record the screen, for
// the program that runs it.
import AppKit
import ApplicationServices

func fail(_ why: String) -> Never {
    FileHandle.standardError.write(Data((why + "\n").utf8))
    exit(1)
}

// Options may stand anywhere after the command.
var words: [String] = []
var options: [String: String] = [:]
do {
    var rest = Array(CommandLine.arguments.dropFirst())
    while !rest.isEmpty {
        let w = rest.removeFirst()
        switch w {
        case "-right", "-double": options[w] = "yes"
        case "-n", "-hold", "-steps", "-window":
            guard !rest.isEmpty else { fail("\(w) needs a value") }
            options[w] = rest.removeFirst()
        default: words.append(w)
        }
    }
}
guard words.count >= 2, let pid = pid_t(words[1]) else { fail("drive <command> <pid> ..., see the top of parity/drive/main.swift") }
let command = words[0]
let args = Array(words.dropFirst(2))
guard let program = NSRunningApplication(processIdentifier: pid) else { fail("no program with a window has the pid \(pid)") }
let app = AXUIElementCreateApplication(pid)

func number(_ s: String) -> Double {
    guard let v = Double(s) else { fail("\(s) is not a number") }
    return v
}

func option(_ name: String, _ otherwise: Double) -> Double { options[name].map(number) ?? otherwise }

func wait(_ seconds: Double) { usleep(useconds_t(seconds * 1e6)) }

// MARK: windows

struct Window {
    let id: CGWindowID
    let title: String
    let layer: Int
    let frame: CGRect
}

/// Front to back.
func windows() -> [Window] {
    let all = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
    return all.compactMap { w in
        guard w[kCGWindowOwnerPID as String] as? pid_t == pid, let id = w[kCGWindowNumber as String] as? CGWindowID,
              let bounds = w[kCGWindowBounds as String] as? NSDictionary, let frame = CGRect(dictionaryRepresentation: bounds) else { return nil }
        return Window(id: id, title: w[kCGWindowName as String] as? String ?? "", layer: w[kCGWindowLayer as String] as? Int ?? 0, frame: frame)
    }
}

func target() -> Window {
    let own = windows().filter { $0.layer == 0 && $0.frame.height > 100 }
    let want = options["-window"]
    guard let w = own.first(where: { want == nil || $0.title.contains(want!) }) else { fail("\(pid) shows no such window") }
    return w
}

// MARK: accessibility

func read(_ e: AXUIElement, _ name: String) -> AnyObject? {
    var v: AnyObject?
    return AXUIElementCopyAttributeValue(e, name as CFString, &v) == .success ? v : nil
}

func text(_ e: AXUIElement, _ name: String) -> String {
    guard let v = read(e, name) else { return "" }
    return (v as? String) ?? (v as? NSNumber)?.stringValue ?? ""
}

func frame(_ e: AXUIElement) -> CGRect {
    var at = CGPoint.zero, size = CGSize.zero
    if let v = read(e, kAXPositionAttribute) { AXValueGetValue(v as! AXValue, .cgPoint, &at) }
    if let v = read(e, kAXSizeAttribute) { AXValueGetValue(v as! AXValue, .cgSize, &size) }
    return CGRect(origin: at, size: size)
}

struct Node {
    let element: AXUIElement
    let depth: Int
    let role, name, value: String
    let enabled: Bool
    let frame: CGRect
}

func walk(_ e: AXUIElement, _ depth: Int, _ into: inout [Node]) {
    let name = [text(e, kAXTitleAttribute), text(e, kAXDescriptionAttribute)].filter { !$0.isEmpty }.joined(separator: " / ")
    into.append(Node(element: e, depth: depth, role: text(e, kAXRoleAttribute).replacingOccurrences(of: "AX", with: ""), name: name, value: text(e, kAXValueAttribute),
                     enabled: (read(e, kAXEnabledAttribute) as? Bool) ?? true, frame: frame(e)))
    for child in read(e, kAXChildrenAttribute) as? [AXUIElement] ?? [] { walk(child, depth + 1, &into) }
}

/// All its windows, without the menu bar.
func nodes() -> [Node] {
    var all: [Node] = []
    for w in read(app, kAXWindowsAttribute) as? [AXUIElement] ?? [] {
        if let want = options["-window"], !text(w, kAXTitleAttribute).contains(want) { continue }
        walk(w, 0, &all)
    }
    return all
}

func line(_ n: Node, _ origin: CGPoint) -> String {
    let f = n.frame.offsetBy(dx: -origin.x, dy: -origin.y)
    let flat = { (s: String) in s.replacingOccurrences(of: "\n", with: "\\n") }
    return String(repeating: "  ", count: n.depth) + n.role + (n.name.isEmpty ? "" : " \"\(flat(n.name))\"") + (n.value.isEmpty ? "" : " = \(flat(n.value))")
        + (n.enabled ? "" : " (disabled)") + " @\(Int(f.minX)),\(Int(f.minY)) \(Int(f.width))x\(Int(f.height))"
}

let controls: Set = ["Button", "TextField", "TextArea", "CheckBox", "RadioButton", "PopUpButton", "MenuItem", "Link", "Slider", "Switch", "DisclosureTriangle"]

/// What is called name, or holds it when nothing is, controls before the rest.
/// What lies in another one that fits, as the text of a row does, does not
/// count again.
func named(_ name: String) -> [Node] {
    let all = nodes()
    func outermost(_ fits: (Node) -> Bool) -> [Node] {
        var out: [Node] = [], within: Int?
        for n in all {
            if let d = within, n.depth > d { continue }
            within = nil
            if n.depth > 0, n.frame.width > 0, fits(n) {
                out.append(n)
                within = n.depth
            }
        }
        return out
    }
    let exact = { (n: Node) in n.name == name || n.value == name }
    let holds = { (n: Node) in n.name.contains(name) || n.value.contains(name) }
    for fits in [{ controls.contains($0.role) && exact($0) }, exact, { controls.contains($0.role) && holds($0) }, holds] as [(Node) -> Bool] {
        let found = outermost(fits)
        if !found.isEmpty { return found }
    }
    return []
}

/// The one called name, or the one -n says of several.
func one(_ name: String) -> Node {
    let found = named(name), n = Int(option("-n", 1))
    guard n >= 1, n <= found.count else { fail("found \(found.count) of \"\(name)\"") }
    if options["-n"] == nil, found.count > 1 {
        let origin = target().frame.origin
        fail("\(found.count) are called \"\(name)\", take one with -n:\n" + found.map { line($0, origin) }.joined(separator: "\n"))
    }
    return found[n - 1]
}

func done(_ got: AXError, _ what: String) {
    if got != .success { fail("\(what): AXError \(got.rawValue)") }
}

// MARK: events

/// The place on the screen that the words name: two numbers in the window, or
/// the name of something in it.
func place(_ s: [String]) -> CGPoint {
    let origin = target().frame.origin
    if s.count == 2, let x = Double(s[0]), let y = Double(s[1]) { return CGPoint(x: origin.x + x, y: origin.y + y) }
    guard s.count == 1 else { fail("where? give x y, or a name") }
    let f = one(s[0]).frame
    return CGPoint(x: f.midX, y: f.midY)
}

let source = CGEventSource(stateID: .privateState)

/// Where the user had the pointer, once this has taken it.
var pointer: CGPoint?

/// The mouse is the Mac's own, taken for a moment from a user who has let go of
/// it. Events for one program alone looked better, but clicks among them get
/// lost on a second screen, and the wheel never arrives at all.
func mouse(_ type: CGEventType, _ at: CGPoint, clicks: Int64 = 1, button: CGMouseButton = .left) {
    ours(at)
    guard let ev = CGEvent(mouseEventSource: source, mouseType: type, mouseCursorPosition: at, mouseButton: button) else { fail("no event") }
    ev.setIntegerValueField(.mouseEventClickState, value: clicks)
    ev.post(tap: .cghidEventTap)
}

/// Stops short of touching anybody else's window.
func ours(_ at: CGPoint) {
    let all = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
    let top = all.first { w in
        guard let b = w[kCGWindowBounds as String] as? NSDictionary, let r = CGRect(dictionaryRepresentation: b) else { return false }
        return (w[kCGWindowLayer as String] as? Int ?? 0) < 24 && (w[kCGWindowAlpha as String] as? Double ?? 1) > 0 && r.contains(at)
    }
    guard top?[kCGWindowOwnerPID as String] as? pid_t == pid, frontmost() == pid else {
        giveBack()
        fail("something else is at \(at)")
    }
    if pointer == nil { pointer = CGEvent(source: nil)?.location }
}

func frontmost() -> pid_t? {
    RunLoop.current.run(until: Date().addingTimeInterval(0.002)) // or the workspace never hears of a change
    return NSWorkspace.shared.frontmostApplication?.processIdentifier
}

func giveBack() {
    if let p = pointer { CGWarpMouseCursorPosition(p) }
    pointer = nil
}

func click(_ at: CGPoint) {
    let right = options["-right"] != nil
    mouse(.mouseMoved, at)
    wait(0.05)
    for n in 1...(options["-double"] != nil ? 2 : 1) {
        mouse(right ? .rightMouseDown : .leftMouseDown, at, clicks: Int64(n), button: right ? .right : .left)
        wait(option("-hold", 0.06))
        mouse(right ? .rightMouseUp : .leftMouseUp, at, clicks: Int64(n), button: right ? .right : .left)
        wait(0.06)
    }
}

/// Keys go to the window with the keyboard, which only the program in front
/// has. What the user types meanwhile would end up there too, so this waits
/// for them to stop.
func raise() {
    let idle = { CGEventSource.secondsSinceLastEventType(.hidSystemState, eventType: CGEventType(rawValue: ~0)!) }
    for _ in 0..<120 where idle() < 4 { wait(0.5) }
    if idle() < 4 { fail("the user is at the Mac") }
    for _ in 0..<20 {
        if NSWorkspace.shared.frontmostApplication?.processIdentifier == pid { return }
        AXUIElementSetAttributeValue(app, kAXFrontmostAttribute as CFString, kCFBooleanTrue)
        RunLoop.current.run(until: Date().addingTimeInterval(0.1)) // or the workspace never hears of it
    }
    fail("cannot bring \(pid) in front")
}

let codes: [String: CGKeyCode] = [
    "a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9, "b": 11, "q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17,
    "1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23, "=": 24, "9": 25, "7": 26, "-": 27, "8": 28, "0": 29, "]": 30, "o": 31, "u": 32, "[": 33,
    "i": 34, "p": 35, "l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42, ",": 43, "/": 44, "n": 45, "m": 46, ".": 47, "`": 50,
    "return": 36, "tab": 48, "space": 49, "delete": 51, "esc": 53, "left": 123, "right": 124, "down": 125, "up": 126, "home": 115, "end": 119, "pageup": 116, "pagedown": 121,
]

func key(_ keys: String) {
    var parts = keys.lowercased().split(separator: "+").map(String.init)
    guard let last = parts.popLast(), let code = codes[last] else { fail("no key \(keys)") }
    var flags: CGEventFlags = []
    for p in parts {
        switch p {
        case "cmd": flags.insert(.maskCommand)
        case "shift": flags.insert(.maskShift)
        case "alt", "option": flags.insert(.maskAlternate)
        case "ctrl": flags.insert(.maskControl)
        default: fail("no modifier \(p)")
        }
    }
    for down in [true, false] {
        guard let ev = CGEvent(keyboardEventSource: source, virtualKey: code, keyDown: down) else { fail("no event") }
        ev.flags = flags
        ev.postToPid(pid)
        wait(0.03)
    }
}

/// Pasted and not typed: typed letters go through the user's input method.
func paste(_ s: String) {
    let board = NSPasteboard.general
    let had = (board.pasteboardItems ?? []).map { item in item.types.compactMap { t in item.data(forType: t).map { (t, $0) } } }
    let ours = NSPasteboardItem()
    ours.setString(s, forType: .string)
    ours.setString("", forType: NSPasteboard.PasteboardType("org.nspasteboard.TransientType")) // clipboard managers leave it alone
    board.clearContents()
    board.writeObjects([ours])
    let count = board.changeCount
    key("cmd+v")
    wait(0.5)
    guard board.changeCount == count else { return } // the user copied something meanwhile
    board.clearContents()
    board.writeObjects(had.map { types in
        let item = NSPasteboardItem()
        for (t, d) in types { item.setData(d, forType: t) }
        return item
    })
}

// MARK: commands

if !["windows", "shot"].contains(command), !AXIsProcessTrusted() { fail("the program that runs this may not control the Mac: System Settings, Privacy, Accessibility") }

switch command {
case "windows":
    for w in windows() { print(w.id, "layer \(w.layer)", "\(Int(w.frame.minX)),\(Int(w.frame.minY)) \(Int(w.frame.width))x\(Int(w.frame.height))", w.title) }
case "tree":
    let origin = target().frame.origin
    for n in nodes() { print(line(n, origin)) }
case "find":
    let origin = target().frame.origin
    for n in named(args.first ?? "") { print(line(n, origin)) }
case "press":
    done(AXUIElementPerformAction(one(args.first ?? "").element, kAXPressAction as CFString), "press")
case "set":
    guard args.count == 2 else { fail("set <name> <text>") }
    done(AXUIElementSetAttributeValue(one(args[0]).element, kAXValueAttribute as CFString, args[1] as CFString), "set")
case "focus":
    done(AXUIElementSetAttributeValue(one(args[0]).element, kAXFocusedAttribute as CFString, true as CFBoolean), "focus")
case "menu":
    guard let bar = read(app, kAXMenuBarAttribute) else { fail("no menu bar") }
    var at = bar as! AXUIElement
    // The items of a menu lie in an AXMenu below its title.
    func items(_ e: AXUIElement) -> [AXUIElement] {
        (read(e, kAXChildrenAttribute) as? [AXUIElement] ?? []).flatMap { text($0, kAXRoleAttribute) == kAXMenuRole ? read($0, kAXChildrenAttribute) as? [AXUIElement] ?? [] : [$0] }
    }
    for want in args {
        guard let next = items(at).first(where: { text($0, kAXTitleAttribute) == want }) else { fail("no \"\(want)\" among: " + items(at).map { text($0, kAXTitleAttribute) }.joined(separator: ", ")) }
        at = next
    }
    // Pressing the title of a menu would open it and leave it open.
    let below = items(at)
    if !below.isEmpty {
        print(below.map { text($0, kAXTitleAttribute) }.filter { !$0.isEmpty }.joined(separator: "\n"))
        break
    }
    guard (read(at, kAXEnabledAttribute) as? Bool) ?? true else { fail("\"\(args.last!)\" is greyed out") }
    done(AXUIElementPerformAction(at, kAXPressAction as CFString), "menu")
case "click":
    raise()
    click(place(args))
    giveBack()
case "hover":
    raise()
    mouse(.mouseMoved, place(args))
    wait(option("-hold", 1))
    giveBack()
case "drag":
    guard args.count == 4 else { fail("drag <x> <y> <x> <y>") }
    raise()
    let from = place(Array(args[0..<2])), to = place(Array(args[2..<4]))
    mouse(.mouseMoved, from)
    wait(0.05)
    mouse(.leftMouseDown, from)
    for i in 1...20 {
        wait(0.016)
        let at = CGPoint(x: from.x + (to.x - from.x) * Double(i) / 20, y: from.y + (to.y - from.y) * Double(i) / 20)
        guard let ev = CGEvent(mouseEventSource: source, mouseType: .leftMouseDragged, mouseCursorPosition: at, mouseButton: .left) else { fail("no event") }
        ev.post(tap: .cghidEventTap)
    }
    wait(0.1)
    CGEvent(mouseEventSource: source, mouseType: .leftMouseUp, mouseCursorPosition: to, mouseButton: .left)?.post(tap: .cghidEventTap)
    wait(0.05)
    giveBack()
case "scroll":
    guard args.count == 3 else { fail("scroll <x> <y> <by>") }
    let at = place(Array(args[0..<2])), steps = max(1, Int(option("-steps", 1)))
    raise()
    mouse(.mouseMoved, at)
    wait(0.05)
    for _ in 0..<steps {
        ours(at)
        guard let ev = CGEvent(scrollWheelEvent2Source: source, units: .pixel, wheelCount: 1, wheel1: Int32(number(args[2]) / Double(steps)), wheel2: 0, wheel3: 0) else { fail("no event") }
        ev.location = at
        ev.post(tap: .cghidEventTap)
        wait(0.016)
    }
    giveBack()
case "key":
    raise()
    for k in args { key(k) }
case "paste":
    raise()
    paste(args.joined(separator: " "))
case "size":
    guard args.count == 2 else { fail("size <w> <h>") }
    var size = CGSize(width: number(args[0]), height: number(args[1]))
    let want = target().title
    for w in read(app, kAXWindowsAttribute) as? [AXUIElement] ?? [] where text(w, kAXTitleAttribute) == want {
        AXUIElementSetAttributeValue(w, kAXSizeAttribute as CFString, AXValueCreate(.cgSize, &size)!)
        let got = frame(w).size
        print(Int(got.width), Int(got.height)) // the window may not go that far
    }
case "raise":
    raise()
case "shot":
    guard let file = args.first else { fail("shot <pid> <file>") }
    let cam = Process()
    cam.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
    cam.arguments = ["-x", "-o", "-l", "\(target().id)", file]
    do { try cam.run() } catch { fail("\(error)") }
    cam.waitUntilExit()
    if cam.terminationStatus != 0 { fail("no picture, may the program that runs this record the screen?") }
default:
    fail("no command \(command)")
}
