// film records every frame of one window, by itself, whatever covers it, for
// the gallery's frame by frame check: film <window number> <seconds> <folder>.
// Each frame goes to the folder as it comes, named by its time in
// microseconds, as raw BGRA pixels after a header of three little-endian
// uint32s (width, height, bytes a row): the check reads them and lets them
// go, and nothing piles up in memory. It needs leave to record the screen,
// as screencapture does. Build it with swiftc -O.
import AppKit
import ScreenCaptureKit

let args = Array(CommandLine.arguments.dropFirst())

func fail(_ why: String) -> Never {
    FileHandle.standardError.write(Data((why + "\n").utf8))
    exit(1)
}

final class Frames: NSObject, SCStreamOutput {
    let folder: URL
    var count = 0
    init(_ folder: URL) { self.folder = folder }

    func stream(_ stream: SCStream, didOutputSampleBuffer buffer: CMSampleBuffer, of type: SCStreamOutputType) {
        guard let info = (CMSampleBufferGetSampleAttachmentsArray(buffer, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]])?.first,
              info[.status] as? Int == SCFrameStatus.complete.rawValue, let pixels = buffer.imageBuffer else { return }
        CVPixelBufferLockBaseAddress(pixels, .readOnly)
        defer { CVPixelBufferUnlockBaseAddress(pixels, .readOnly) }
        let w = CVPixelBufferGetWidth(pixels), h = CVPixelBufferGetHeight(pixels), row = CVPixelBufferGetBytesPerRow(pixels)
        guard let base = CVPixelBufferGetBaseAddress(pixels) else { return }
        var head = Data()
        for v in [UInt32(w), UInt32(h), UInt32(row)] { withUnsafeBytes(of: v.littleEndian) { head.append(contentsOf: $0) } }
        head.append(Data(bytes: base, count: row * h))
        let url = folder.appendingPathComponent(String(format: "%.0f.raw", buffer.presentationTimeStamp.seconds * 1e6))
        do { try head.write(to: url) } catch { fail("cannot write \(url.path): \(error)") }
        count += 1
    }
}

guard args.count == 3, let number = UInt32(args[0]), let seconds = Double(args[1]) else { fail("film <window> <seconds> <folder>") }
_ = NSApplication.shared
let done = DispatchSemaphore(value: 0)
Task.detached {
    do {
        let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: false)
        guard let window = content.windows.first(where: { $0.windowID == number }) else { fail("no window \(number)") }
        let filter = SCContentFilter(desktopIndependentWindow: window)
        let c = SCStreamConfiguration()
        c.width = Int(window.frame.width * CGFloat(filter.pointPixelScale))
        c.height = Int(window.frame.height * CGFloat(filter.pointPixelScale))
        c.pixelFormat = kCVPixelFormatType_32BGRA
        c.minimumFrameInterval = CMTime(value: 1, timescale: 120)
        c.queueDepth = 8
        c.showsCursor = false
        let frames = Frames(URL(fileURLWithPath: args[2]))
        let stream = SCStream(filter: filter, configuration: c, delegate: nil)
        let queue = DispatchQueue(label: "film")
        try stream.addStreamOutput(frames, type: .screen, sampleHandlerQueue: queue)
        try await stream.startCapture()
        print("rolling")
        fflush(stdout)
        try await Task.sleep(for: .seconds(seconds))
        try await stream.stopCapture()
        queue.sync {} // the last frame written whole
        print("frames \(frames.count)")
    } catch {
        fail("\(error)")
    }
    done.signal()
}
done.wait()
