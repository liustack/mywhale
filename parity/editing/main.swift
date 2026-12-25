// The system's side of parity/editing: takes the steps of each case in a text
// view of AppKit's, in a window that never shows. It reads the cases as JSON
// from its standard input and prints what the text was after each step.
import AppKit

struct Case: Decodable { var id: String, text: String, steps: [String] }

// The system's own table of keys: "^k" to "deleteToEndOfParagraph:".
let table: [String: [Selector]] = {
    let raw = NSDictionary(contentsOfFile: "/System/Library/Frameworks/AppKit.framework/Resources/StandardKeyBinding.dict") as! [String: Any]
    var out: [String: [Selector]] = [:]
    for (k, v) in raw {
        let names = v as? [String] ?? [v as! String]
        var mods = Set<Character>(), rest = k
        while let c = rest.first, rest.count > 1, "@^~$".contains(c) { mods.insert(c); rest.removeFirst() }
        if rest != rest.lowercased(), rest.unicodeScalars.first!.isASCII { mods.insert("$"); rest = rest.lowercased() }
        out[String(mods.sorted()) + rest] = names.map { Selector($0) }
    }
    return out
}()

let named: [String: String] = ["left": "\u{F702}", "right": "\u{F703}", "up": "\u{F700}", "down": "\u{F701}", "backspace": "\u{7F}", "delete": "\u{F728}",
    "enter": "\r", "home": "\u{F729}", "end": "\u{F72B}"]
let marks: [String: Character] = ["cmd": "@", "ctrl": "^", "alt": "~", "shift": "$"]

@MainActor final class Bench {
    let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 640, height: 400), styleMask: [.titled], backing: .buffered, defer: false)
    var view = NSTextView()
    let board = NSPasteboard.withUniqueName()

    func turn(_ seconds: Double = 0.001) { // a step is an event of its own, as undo groups them
        let until = Date(timeIntervalSinceNow: seconds)
        repeat {
            if let e = NSApp.nextEvent(matching: .any, until: min(until, Date(timeIntervalSinceNow: 0.001)), inMode: .default, dequeue: true) { NSApp.sendEvent(e) }
        } while Date() < until
    }

    // box is where character i is, in the window.
    func box(_ i: Int) -> NSRect {
        let s = view.string as NSString
        let r = view.firstRect(forCharacterRange: i < s.length ? s.rangeOfComposedCharacterSequence(at: i) : NSRange(location: i, length: 0), actualRange: nil)
        return window.convertFromScreen(r)
    }

    func mouse(_ type: NSEvent.EventType, _ at: NSPoint, clicks: Int = 1, mods: NSEvent.ModifierFlags = []) -> NSEvent {
        NSEvent.mouseEvent(with: type, location: at, modifierFlags: mods, timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: clicks, pressure: type == .leftMouseUp ? 0 : 1)!
    }

    // press presses at a, goes to b when there is one, and lets go.
    func press(_ a: NSPoint, _ b: NSPoint? = nil, clicks: Int = 1, mods: NSEvent.ModifierFlags = []) {
        if let b { NSApp.postEvent(mouse(.leftMouseDragged, b, clicks: clicks, mods: mods), atStart: false) }
        NSApp.postEvent(mouse(.leftMouseUp, b ?? a, clicks: clicks, mods: mods), atStart: false)
        view.mouseDown(with: mouse(.leftMouseDown, a, clicks: clicks, mods: mods))
        turn()
    }

    func run(_ c: Case) -> [String] {
        let scroll = NSTextView.scrollableTextView()
        scroll.frame = NSRect(x: 0, y: 0, width: 620, height: 400)
        window.contentView = scroll
        view = scroll.documentView as! NSTextView
        view.font = .systemFont(ofSize: 13)
        view.isRichText = false
        view.isAutomaticQuoteSubstitutionEnabled = false
        view.isAutomaticTextReplacementEnabled = false
        view.isAutomaticSpellingCorrectionEnabled = false
        view.isAutomaticDashSubstitutionEnabled = false
        view.string = c.text
        view.allowsUndo = true
        window.makeFirstResponder(view)
        window.undoManager?.removeAllActions()
        window.layoutIfNeeded()
        turn(0.01)
        // Steps count characters as Go does, by code point.
        func unit(_ i: Int) -> Int { String(String.UnicodeScalarView(view.string.unicodeScalars.prefix(i))).utf16.count }
        func edge(_ i: Int) -> NSPoint { let r = box(unit(i)); return NSPoint(x: r.minX + 0.5, y: r.midY) }
        func half(_ i: Int, _ side: String) -> NSPoint {
            let r = box(unit(i)), w = r.width > 0 ? r.width : 4
            return NSPoint(x: r.minX + w * (side == "right" ? 0.75 : 0.25), y: r.midY)
        }
        var out: [String] = []
        for step in c.steps {
            let cut = step.split(separator: " ", maxSplits: 1, omittingEmptySubsequences: false).map(String.init)
            let rest = cut.count > 1 ? cut[1] : "", args = rest.split(separator: " ").map(String.init)
            func n(_ i: Int) -> Int { Int(args[i])! }
            switch cut[0] {
            case "caret": view.setSelectedRange(NSRange(location: unit(n(0)), length: 0))
            case "select": view.setSelectedRange(NSRange(location: unit(n(0)), length: unit(n(1)) - unit(n(0))))
            case "double": press(half(n(0), args[1]), clicks: 2)
            case "triple": press(half(n(0), args[1]), clicks: 3)
            case "shift": press(edge(n(0)), mods: .shift)
            case "drag": press(edge(n(0)), edge(n(1)))
            case "dragwords": press(half(n(0), "left"), args.count > 2 ? half(n(1), args[2]) : edge(n(1)), clicks: 2)
            case "key":
                var parts = rest.split(separator: "+").map(String.init)
                let last = parts.removeLast()
                let k = String(parts.map { marks[$0]! }.sorted()) + (named[last] ?? last)
                if k == "@a" { view.selectAll(nil) } else if let todo = table[k] ?? table[k.replacingOccurrences(of: "$", with: "")] { todo.forEach { view.doCommand(by: $0) } } else { fatalError("no key \(rest)") }
            case "type":
                for ch in rest { view.insertText(String(ch), replacementRange: NSRange(location: NSNotFound, length: 0)); turn() }
            case "commit":
                // As an input method does: what is composed, then the words.
                view.setMarkedText("pin", selectedRange: NSRange(location: 3, length: 0), replacementRange: NSRange(location: NSNotFound, length: 0)); turn()
                view.insertText(rest, replacementRange: NSRange(location: NSNotFound, length: 0))
            case "paste": // off a board of its own: the user's stays
                board.clearContents(); board.setString(rest, forType: .string)
                view.readSelection(from: board, type: .string)
            case "cut":
                view.delete(nil) // cut, without the user's clipboard
            case "wait": turn(Double(n(0)) / 1000)
            case "undo": window.undoManager?.undo()
            case "redo": window.undoManager?.redo()
            default: fatalError("no step \(step)")
            }
            turn()
            let s = view.string as NSString, r = view.selectedRange()
            let a = s.substring(to: r.location), z = s.substring(from: r.location + r.length)
            out.append(r.length == 0 ? a + "|" + z : a + "[" + s.substring(with: r) + "]" + z)
        }
        return out
    }
}

try MainActor.assumeIsolated {
    NSApplication.shared.setActivationPolicy(.prohibited)
    NSApp.finishLaunching()
    let cases = try JSONDecoder().decode([Case].self, from: FileHandle.standardInput.readDataToEndOfFile())
    let bench = Bench()
    var out: [String: [String]] = [:]
    for c in cases { out[c.id] = bench.run(c) }
    FileHandle.standardOutput.write(try JSONEncoder().encode(out))
}
