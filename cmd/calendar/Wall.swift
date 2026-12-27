import Foundation

/// Dates and times as the clock on the wall shows them, in the time zone the Mac is
/// in now: 2026-12-29 for a day, 2026-12-29T15:00 for a minute of it.
enum Wall {
    static var calendar: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = .current
        return c
    }

    static func day(_ date: Date) -> String {
        let p = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", p.year!, p.month!, p.day!)
    }

    static func minute(_ date: Date) -> String {
        let p = calendar.dateComponents([.hour, .minute], from: date)
        return day(date) + String(format: "T%02d:%02d", p.hour!, p.minute!)
    }

    /// The parts of a text of either form. hour is nil for a day.
    static func parts(_ text: String) throws -> DateComponents {
        let bad = Failure(code: "bad_request", message: "\(text) is no date and no time")
        let halves = text.split(separator: "T", omittingEmptySubsequences: false)
        func numbers(_ s: Substring, _ separator: Character, _ widths: [Int]) throws -> [Int] {
            let all = s.split(separator: separator, omittingEmptySubsequences: false)
            guard all.map(\.count) == widths, all.allSatisfy({ $0.allSatisfy { $0.isASCII && $0.isNumber } }) else { throw bad }
            return all.map { Int($0)! }
        }
        guard halves.count == 1 || halves.count == 2 else { throw bad }
        let d = try numbers(halves[0], "-", [4, 2, 2])
        var out = DateComponents(year: d[0], month: d[1], day: d[2])
        if halves.count == 2 {
            let t = try numbers(halves[1], ":", [2, 2])
            guard t[0] < 24, t[1] < 60 else { throw bad }
            out.hour = t[0]
            out.minute = t[1]
        }
        // The 31st of November would be the 1st of December to it.
        guard let at = calendar.date(from: out), calendar.component(.day, from: at) == d[2], calendar.component(.month, from: at) == d[1] else { throw bad }
        return out
    }

    static func date(_ text: String) throws -> Date { calendar.date(from: try parts(text))! }

    /// The end of a range that includes the day or the minute.
    static func end(_ text: String) throws -> Date {
        let p = try parts(text)
        return calendar.date(byAdding: p.hour == nil ? .day : .minute, value: 1, to: calendar.date(from: p)!)!
    }

    static func today(plus days: Int) -> Date {
        calendar.date(byAdding: .day, value: days, to: calendar.startOfDay(for: Date()))!
    }
}
