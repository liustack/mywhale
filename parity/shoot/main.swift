// What the parity bench does to the screen, to its own two windows only:
//
//	shoot idle                           how long the user has left the Mac alone, in seconds
//	shoot front                          the process the user has in front
//	shoot raise <pid>                    puts that process in front again
//	shoot window <pid>                   the number of that process's window
//	shoot film <window> <seconds> <dir> [screen]  films a window and what its program opens over it: frames named by their time, in µs. With screen, all of the screen it is on, still showing that program alone
import AppKit
import ScreenCaptureKit

let args = Array(CommandLine.arguments.dropFirst())

func fail(_ why: String) -> Never {
    FileHandle.standardError.write(Data((why + "\n").utf8))
    exit(1)
}

final class Film: NSObject, SCStreamOutput {
    var frames: [(Double, CGImage)] = []
    let context = CIContext()

    func stream(_ stream: SCStream, didOutputSampleBuffer buffer: CMSampleBuffer, of type: SCStreamOutputType) {
        guard let info = (CMSampleBufferGetSampleAttachmentsArray(buffer, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]])?.first,
              info[.status] as? Int == SCFrameStatus.complete.rawValue, let pixels = buffer.imageBuffer else { return }
        let image = CIImage(cvImageBuffer: pixels)
        // Rendered at once: the stream uses its buffers again.
        guard let copy = context.createCGImage(image, from: image.extent, format: .RGBA8, colorSpace: CGColorSpace(name: CGColorSpace.sRGB)!) else { return }
        frames.append((buffer.presentationTimeStamp.seconds, copy))
    }
}

func film(_ id: CGWindowID, _ seconds: Double, _ dir: String, _ wide: Bool) async throws {
    let all = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
    guard let window = all.windows.first(where: { $0.windowID == id }) else { fail("no window \(id) on screen") }
    // The place of the window, showing the windows of its program and nothing
    // else: a popover or a sheet is a window of its own.
    guard let app = window.owningApplication, let display = all.displays.first(where: { $0.frame.intersects(window.frame) }) else { fail("window \(id) is on no screen") }
    let filter = SCContentFilter(display: display, including: [app], exceptingWindows: [])
    let c = SCStreamConfiguration()
    let part = wide ? display.frame : window.frame
    c.sourceRect = part.offsetBy(dx: -display.frame.minX, dy: -display.frame.minY)
    c.width = Int(part.width * CGFloat(filter.pointPixelScale))
    c.height = Int(part.height * CGFloat(filter.pointPixelScale))
    c.minimumFrameInterval = CMTime(value: 1, timescale: 120)
    c.queueDepth = 8
    c.showsCursor = false
    let film = Film()
    let stream = SCStream(filter: filter, configuration: c, delegate: nil)
    try stream.addStreamOutput(film, type: .screen, sampleHandlerQueue: DispatchQueue(label: "film"))
    try await stream.startCapture()
    try await Task.sleep(for: .milliseconds(300))
    print("rolling \(CMClockGetTime(CMClockGetHostTimeClock()).seconds)")
    fflush(stdout)
    try await Task.sleep(for: .seconds(seconds))
    try await stream.stopCapture()
    for (at, image) in film.frames {
        let url = URL(fileURLWithPath: dir).appendingPathComponent(String(format: "%.0f.png", at * 1e6))
        guard let out = CGImageDestinationCreateWithURL(url as CFURL, "public.png" as CFString, 1, nil) else { fail("cannot write \(url.path)") }
        CGImageDestinationAddImage(out, image, nil)
        if !CGImageDestinationFinalize(out) { fail("cannot write \(url.path)") }
    }
}

func number(_ i: Int) -> Double {
    guard i < args.count, let v = Double(args[i]) else { fail("argument \(i) is not a number") }
    return v
}

_ = NSApplication.shared // connects to the window server, which filming needs

switch args.first {
case "idle":
    print(CGEventSource.secondsSinceLastEventType(.hidSystemState, eventType: CGEventType(rawValue: ~0)!))
case "front":
    print(NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0)
case "raise":
    // An app may no longer bring itself in front: assistive technology may.
    let app = AXUIElementCreateApplication(pid_t(number(1)))
    let got = AXUIElementSetAttributeValue(app, kAXFrontmostAttribute as CFString, kCFBooleanTrue)
    if got != .success { fail("cannot bring \(args[1]) in front: \(got.rawValue)") }
case "window":
    let all = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] ?? []
    guard let own = all.first(where: { $0[kCGWindowOwnerPID as String] as? Int == Int(number(1)) && $0[kCGWindowLayer as String] as? Int == 0 }) else { fail("\(args[1]) shows no window") }
    print(own[kCGWindowNumber as String]!)
case "film":
    let done = DispatchSemaphore(value: 0)
    Task.detached {
        do { try await film(CGWindowID(number(1)), number(2), args[3], args.count > 4) } catch { fail("\(error)") }
        done.signal()
    }
    done.wait()
default:
    fail("shoot idle|front|raise|window|film")
}
