import EventKit
import Foundation

/// A calendar, or a list of reminders.
struct Place: Encodable {
    let id, name, account: String
    let writable, usual: Bool
}

/// An event or a reminder. What the other one has is empty.
struct Entry: Encodable {
    var id = "", title = "", place = "", placeID = "", account = "", location = "", notes = "", url = ""
    var start = "", end = "" // both days when it is all day, and the end counts
    var due = "", finished = ""
    var priority = 0
    var done = false, writable = false, repeats = false
    var people = 0 // others who are invited
    var alerts: [Int] = []
}

struct Nothing: Encodable {}

private func typed(_ kind: String?) throws -> EKEntityType {
    switch kind {
    case "calendar": return .event
    case "reminders": return .reminder
    default: throw Failure(code: "bad_request", message: "no such kind: \(kind ?? "none")")
    }
}

private func access(_ type: EKEntityType) -> String {
    switch EKEventStore.authorizationStatus(for: type) {
    case .notDetermined: return "unasked"
    case .restricted: return "restricted"
    case .denied: return "none"
    case .writeOnly: return "add_only"
    case .fullAccess: return "all"
    @unknown default: return "unknown"
    }
}

private func granted() -> [String: String] { ["calendar": access(.event), "reminders": access(.reminder)] }

func reply(to q: Question) throws {
    if q.ask == "access" { return answer(granted()) }
    let type = try typed(q.kind)
    if q.ask == "request" {
        try request(type)
        return answer(granted())
    }
    // Never reaches for the data without the permission: macOS might ask the user
    // then, at a moment nobody chose.
    let have = access(type)
    guard have == "all" || have == "add_only" && q.ask == "save" && q.id == nil else { throw Failure(code: "not_allowed", message: have) }
    let diary = Diary()
    switch (q.ask, type) {
    case ("places", _): answer(diary.places(type))
    case ("list", .event): answer(try diary.events(q))
    case ("list", _): answer(try diary.reminders(q))
    case ("one", .event): answer(Diary.shown(try diary.event(q.id)))
    case ("one", _): answer(Diary.shown(try diary.reminder(q.id)))
    case ("save", .event): answer(try diary.save(event: q))
    case ("save", _): answer(try diary.save(reminder: q))
    case ("delete", _):
        try diary.delete(q, type)
        answer(Nothing())
    default: throw Failure(code: "bad_request", message: "no such question: \(q.ask)")
    }
}

/// Asks the user, which macOS does once. It takes as long as the user does.
private func request(_ type: EKEntityType) throws {
    let store = EKEventStore()
    let over = DispatchSemaphore(value: 0)
    var failed: Error?
    let done: EKEventStoreRequestAccessCompletionHandler = { _, error in
        failed = error
        over.signal()
    }
    if type == .event { store.requestFullAccessToEvents(completion: done) } else { store.requestFullAccessToReminders(completion: done) }
    over.wait()
    if let failed { throw failed }
}

final class Diary {
    private let store = EKEventStore()

    func places(_ type: EKEntityType) -> [Place] {
        let usual = type == .event ? store.defaultCalendarForNewEvents : store.defaultCalendarForNewReminders()
        return store.calendars(for: type).map {
            Place(id: $0.calendarIdentifier, name: $0.title, account: $0.source?.title ?? "", writable: $0.allowsContentModifications,
                  usual: $0.calendarIdentifier == usual?.calendarIdentifier)
        }
    }

    private func place(_ id: String?, _ type: EKEntityType) throws -> EKCalendar? {
        guard let id else { return nil }
        guard let c = store.calendars(for: type).first(where: { $0.calendarIdentifier == id }) else {
            throw Failure(code: "not_found", message: "that calendar or list is not there")
        }
        guard c.allowsContentModifications else { throw Failure(code: "read_only", message: c.title) }
        return c
    }

    private func writable<T: EKCalendarItem>(_ item: T) throws -> T {
        guard item.calendar?.allowsContentModifications ?? false else { throw Failure(code: "read_only", message: item.calendar?.title ?? "") }
        return item
    }

    private func write(_ set: Fields, to item: EKCalendarItem) throws {
        if let title = set.title { item.title = title }
        if let notes = set.notes { item.notes = notes.isEmpty ? nil : notes }
        if let location = set.location { item.location = location.isEmpty ? nil : location }
        if let every = set.every {
            let all: [String: EKRecurrenceFrequency] = ["day": .daily, "week": .weekly, "month": .monthly, "year": .yearly]
            guard let often = all[every] else { throw Failure(code: "bad_request", message: "no such repetition: \(every)") }
            let until = try set.until.map { EKRecurrenceEnd(end: try Wall.end($0).addingTimeInterval(-1)) }
            item.recurrenceRules = [EKRecurrenceRule(recurrenceWith: often, interval: 1, end: until)]
        }
    }

    func delete(_ q: Question, _ type: EKEntityType) throws {
        if type == .event {
            try store.remove(try writable(try event(q.id)), span: q.span, commit: true)
        } else {
            try store.remove(try writable(try reminder(q.id)), commit: true)
        }
    }

    // MARK: Events

    /// All of a series have one identifier, so the time each begins goes with it. One
    /// that was moved since is then not found, instead of taken for what was meant.
    private static func name(_ e: EKEvent) -> String { "\(e.eventIdentifier ?? "")@\(Int(e.startDate.timeIntervalSince1970))" }

    static func shown(_ e: EKEvent) -> Entry {
        let whole = e.isAllDay
        let last = max(e.startDate, e.endDate.addingTimeInterval(-1))
        return Entry(
            id: name(e), title: e.title ?? "", place: e.calendar?.title ?? "", placeID: e.calendar?.calendarIdentifier ?? "", account: e.calendar?.source?.title ?? "",
            location: e.location ?? "", notes: e.notes ?? "", url: e.url?.absoluteString ?? "",
            start: whole ? Wall.day(e.startDate) : Wall.minute(e.startDate), end: whole ? Wall.day(last) : Wall.minute(e.endDate),
            writable: e.calendar?.allowsContentModifications ?? false, repeats: e.hasRecurrenceRules || e.isDetached,
            people: (e.attendees ?? []).filter { !$0.isCurrentUser }.count,
            alerts: (e.alarms ?? []).filter { $0.absoluteDate == nil }.map { Int(-$0.relativeOffset / 60) })
    }

    func events(_ q: Question) throws -> [Entry] {
        let from = try q.from.map(Wall.date) ?? Wall.today(plus: -(q.back ?? 0))
        let to = try q.to.map(Wall.end) ?? (q.from == nil ? Wall.today(plus: 1 + (q.ahead ?? 0)) : Wall.calendar.date(byAdding: .day, value: 1 + (q.ahead ?? 0), to: from)!)
        let range = store.predicateForEvents(withStart: from, end: to, calendars: nil)
        return store.events(matching: range).sorted { $0.startDate < $1.startDate }.map(Self.shown)
    }

    func event(_ id: String?) throws -> EKEvent {
        guard let id, let cut = id.lastIndex(of: "@"), let start = Double(id[id.index(after: cut)...]) else {
            throw Failure(code: "bad_request", message: "that is no id of an event")
        }
        let at = Date(timeIntervalSince1970: start)
        let range = store.predicateForEvents(withStart: at.addingTimeInterval(-1), end: at.addingTimeInterval(1), calendars: nil)
        guard let found = store.events(matching: range).first(where: { Self.name($0) == id }) else {
            throw Failure(code: "not_found", message: "it is not there any more, or was moved")
        }
        return found
    }

    func save(event q: Question) throws -> Entry {
        guard let set = q.set else { throw Failure(code: "bad_request", message: "there is nothing to write") }
        let event: EKEvent
        var length = 3600.0, days = 0 // as long as it was, or an hour, or the day
        if q.id != nil {
            event = try writable(try self.event(q.id))
            if event.isAllDay {
                let last = max(event.startDate, event.endDate.addingTimeInterval(-1))
                days = Wall.calendar.dateComponents([.day], from: event.startDate, to: last).day!
            } else {
                length = event.endDate.timeIntervalSince(event.startDate)
            }
            if let place = try place(set.place, .event) { event.calendar = place }
        } else {
            event = EKEvent(eventStore: store)
            guard let place = try place(set.place, .event) ?? store.defaultCalendarForNewEvents else {
                throw Failure(code: "not_found", message: "there is no calendar to put it in")
            }
            event.calendar = place
        }
        if let start = set.start {
            let whole = try Wall.parts(start).hour == nil
            let begin = try Wall.date(start)
            let same = whole ? Wall.calendar.date(byAdding: .day, value: days, to: begin)! : begin.addingTimeInterval(length)
            event.isAllDay = whole
            event.startDate = begin
            event.endDate = try set.end.map(Wall.date) ?? same
        }
        try write(set, to: event)
        if let alerts = set.alerts { event.alarms = alerts.map { EKAlarm(relativeOffset: Double(-60 * $0)) } }
        try store.save(event, span: q.span, commit: true)
        return Self.shown(event)
    }

    // MARK: Reminders

    static func shown(_ r: EKReminder) -> Entry {
        var due = ""
        if let parts = r.dueDateComponents, let at = Wall.calendar.date(from: parts) { due = parts.hour == nil ? Wall.day(at) : Wall.minute(at) }
        return Entry(
            id: r.calendarItemIdentifier, title: r.title ?? "", place: r.calendar?.title ?? "", placeID: r.calendar?.calendarIdentifier ?? "", account: r.calendar?.source?.title ?? "",
            notes: r.notes ?? "", url: r.url?.absoluteString ?? "", due: due, finished: r.completionDate.map(Wall.minute) ?? "",
            priority: r.priority, done: r.isCompleted, writable: r.calendar?.allowsContentModifications ?? false, repeats: r.hasRecurrenceRules)
    }

    func reminders(_ q: Question) throws -> [Entry] {
        let from = try q.from.map(Wall.date) ?? q.back.map { Wall.today(plus: -$0) }
        let to = try q.to.map(Wall.end) ?? q.ahead.map { Wall.today(plus: 1 + $0) }
        let wanted = q.done ?? false
            ? store.predicateForCompletedReminders(withCompletionDateStarting: from, ending: to, calendars: nil)
            : store.predicateForIncompleteReminders(withDueDateStarting: from, ending: to, calendars: nil)
        let over = DispatchSemaphore(value: 0)
        var found: [Entry]?
        store.fetchReminders(matching: wanted) {
            found = $0?.map(Self.shown)
            over.signal()
        }
        over.wait()
        guard let found else { throw Failure(code: "refused", message: "the reminders could not be read") }
        return found
    }

    func reminder(_ id: String?) throws -> EKReminder {
        guard let id, let found = store.calendarItem(withIdentifier: id) as? EKReminder else {
            throw Failure(code: "not_found", message: "it is not there any more")
        }
        return found
    }

    func save(reminder q: Question) throws -> Entry {
        guard let set = q.set else { throw Failure(code: "bad_request", message: "there is nothing to write") }
        let reminder: EKReminder
        if q.id != nil {
            reminder = try writable(try self.reminder(q.id))
            if let place = try place(set.place, .reminder) { reminder.calendar = place }
        } else {
            reminder = EKReminder(eventStore: store)
            guard let place = try place(set.place, .reminder) ?? store.defaultCalendarForNewReminders() else {
                throw Failure(code: "not_found", message: "there is no list to put it in")
            }
            reminder.calendar = place
        }
        if let due = set.due {
            // What rang at the old time would go on ringing then.
            reminder.alarms = reminder.alarms?.filter { $0.absoluteDate == nil }
            reminder.dueDateComponents = nil
            if !due.isEmpty {
                var parts = try Wall.parts(due)
                parts.calendar = Calendar(identifier: .gregorian) // any other raises an exception
                if parts.hour != nil {
                    parts.timeZone = .current
                    reminder.addAlarm(EKAlarm(absoluteDate: try Wall.date(due)))
                }
                reminder.dueDateComponents = parts
            }
        }
        try write(set, to: reminder)
        if let priority = set.priority { reminder.priority = priority }
        if let done = set.done { reminder.isCompleted = done }
        try store.save(reminder, commit: true)
        return Self.shown(reminder)
    }
}

private extension Question {
    var span: EKSpan { future ?? false ? .futureEvents : .thisEvent }
}
