// film records every frame of one window, by itself, whatever covers it, for
// the gallery's spike: film <window number> <seconds> <folder>. Each frame is
// a PNG named by its time in microseconds. It needs leave to record the
// screen, as screencapture does.
import AppKit
import ScreenCaptureKit

let args = Array(CommandLine.arguments.dropFirst())

func fail(_ why: String) -> Never {
    FileHandle.standardError.write(Data((why + "\n").utf8))
    exit(1)
}

final class Frames: NSObject, SCStreamOutput {
    var all: [(Double, CGImage)] = []
    let context = CIContext()

    func stream(_ stream: SCStream, didOutputSampleBuffer buffer: CMSampleBuffer, of type: SCStreamOutputType) {
        guard let info = (CMSampleBufferGetSampleAttachmentsArray(buffer, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]])?.first,
              info[.status] as? Int == SCFrameStatus.complete.rawValue, let pixels = buffer.imageBuffer else { return }
        let image = CIImage(cvImageBuffer: pixels)
        guard let copy = context.createCGImage(image, from: image.extent, format: .RGBA8, colorSpace: CGColorSpace(name: CGColorSpace.sRGB)!) else { return }
        all.append((buffer.presentationTimeStamp.seconds, copy))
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
        c.minimumFrameInterval = CMTime(value: 1, timescale: 120)
        c.queueDepth = 8
        c.showsCursor = false
        let frames = Frames()
        let stream = SCStream(filter: filter, configuration: c, delegate: nil)
        try stream.addStreamOutput(frames, type: .screen, sampleHandlerQueue: DispatchQueue(label: "film"))
        try await stream.startCapture()
        print("rolling")
        fflush(stdout)
        try await Task.sleep(for: .seconds(seconds))
        try await stream.stopCapture()
        for (at, image) in frames.all {
            let url = URL(fileURLWithPath: args[2]).appendingPathComponent(String(format: "%.0f.png", at * 1e6))
            guard let out = CGImageDestinationCreateWithURL(url as CFURL, "public.png" as CFString, 1, nil) else { fail("cannot write \(url.path)") }
            CGImageDestinationAddImage(out, image, nil)
            if !CGImageDestinationFinalize(out) { fail("cannot write \(url.path)") }
        }
        print("frames \(frames.all.count)")
    } catch {
        fail("\(error)")
    }
    done.signal()
}
done.wait()
