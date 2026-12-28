// Where the card that says what to click goes next to System Settings. This file
// is ours, the rest of the card comes with dsh.
import CoreGraphics

enum GuideSpot {
    /// What stays free between the card and the edges of the screen.
    static let margin: CGFloat = 12
    /// What stays free between the card and System Settings.
    static let gap: CGFloat = 4

    /// The place of the card: beside the window of System Settings, whole on the
    /// screen, and over none of its windows, the ones it opens to have a thing
    /// confirmed among them. Sizes are those the card can take, the one it likes
    /// best first. Each is tried below, above, right and left of the window.
    ///
    /// Where the screen leaves no such place, the card lies on the window in the
    /// first size, as little as can be over what was opened, and rather over the
    /// top of the window than over the foot of its list.
    static func frame(settings: CGRect, opened: [CGRect], visible: CGRect, sizes: [CGSize]) -> CGRect {
        let room = visible.insetBy(dx: margin, dy: margin)
        var crowded: [CGRect] = []
        for (index, wanted) in sizes.enumerated() {
            let size = CGSize(width: min(wanted.width, room.width), height: min(wanted.height, room.height))
            let x = within(settings.midX - size.width / 2, room.minX, room.maxX - size.width)
            let y = within(settings.midY - size.height / 2, room.minY, room.maxY - size.height)
            let below = CGRect(origin: CGPoint(x: x, y: settings.minY - gap - size.height), size: size)
            let above = CGRect(origin: CGPoint(x: x, y: settings.maxY + gap), size: size)
            let right = CGRect(origin: CGPoint(x: settings.maxX + gap, y: y), size: size)
            let left = CGRect(origin: CGPoint(x: settings.minX - gap - size.width, y: y), size: size)
            for frame in [below, above, right, left] where room.contains(frame) && !settings.intersects(frame)
                && !opened.contains(where: { $0.intersects(frame) }) {
                return frame
            }
            if index == 0 { crowded = [above, right, left, below].map { held($0, in: room) } }
        }
        var best = crowded[0]
        for frame in crowded.dropFirst() where covered(opened, by: frame) < covered(opened, by: best) { best = frame }
        return best
    }

    /// The card where the user put it: as far from the corner of the window as
    /// it was, and whole on the screen.
    static func frame(settings: CGRect, kept: CGSize, size: CGSize, visible: CGRect) -> CGRect {
        let room = visible.insetBy(dx: margin, dy: margin)
        let fit = CGSize(width: min(size.width, room.width), height: min(size.height, room.height))
        return held(CGRect(origin: CGPoint(x: settings.minX + kept.width, y: settings.minY + kept.height), size: fit), in: room)
    }

    private static func held(_ frame: CGRect, in room: CGRect) -> CGRect {
        CGRect(x: within(frame.minX, room.minX, room.maxX - frame.width),
               y: within(frame.minY, room.minY, room.maxY - frame.height), width: frame.width, height: frame.height)
    }

    private static func within(_ value: CGFloat, _ least: CGFloat, _ most: CGFloat) -> CGFloat {
        min(max(value, least), max(least, most))
    }

    private static func covered(_ windows: [CGRect], by frame: CGRect) -> CGFloat {
        windows.reduce(0) { sum, window in
            let both = window.intersection(frame)
            return both.isNull ? sum : sum + both.width * both.height
        }
    }
}
