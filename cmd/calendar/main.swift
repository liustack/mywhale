import Foundation

// The program that reads and changes the user's Calendar and Reminders for
// MyWhale. macOS gives the permissions to this one and not to MyWhale, so what a
// whale runs in a terminal does not get hold of them.
//
// It answers one question and ends: a line of JSON comes in on standard input, one
// goes out. So it always sees the permission, the time zone and the data as they
// are now. It decides nothing. What whales may do, and what the user is asked
// about, is up to the package calendar.

struct Failure: Error {
    let code: String
    let message: String
}

struct Question: Decodable {
    var ask: String
    var kind: String?
    /// The range of a list. A day at its end counts with all of its hours. Without
    /// them it is so many days back and ahead, counted from today.
    var from: String?
    var to: String?
    var back: Int?
    var ahead: Int?
    var done: Bool? // the reminders that are, instead of those that are not
    var id: String?
    var future: Bool? // the later ones of a series too
    var set: Fields?
}

/// What is to be written. What is not there stays as it is, and an empty text
/// takes away what was there.
struct Fields: Decodable {
    var place: String? // the identifier of a calendar or a list
    var title: String?
    var notes: String?
    var location: String?
    var start: String?
    var end: String?
    var alerts: [Int]? // minutes before
    var every: String?
    var until: String?
    var due: String?
    var priority: Int?
    var done: Bool?
}

struct Answer<T: Encodable>: Encodable {
    let result: T
    let now: String
    let zone: String
}

struct Refusal: Encodable {
    struct Why: Encodable { let code, message: String }
    let error: Why
}

func say<T: Encodable>(_ answer: T) {
    let encoder = JSONEncoder()
    encoder.outputFormatting = [.withoutEscapingSlashes]
    guard var text = try? encoder.encode(answer) else { exit(2) }
    text.append(0x0A)
    FileHandle.standardOutput.write(text)
}

func answer<T: Encodable>(_ result: T) {
    say(Answer(result: result, now: Wall.minute(Date()), zone: TimeZone.current.identifier))
}

do {
    try standAlone()
    try checkCaller()
    guard let line = readLine(strippingNewline: true), let question = try? JSONDecoder().decode(Question.self, from: Data(line.utf8)) else {
        throw Failure(code: "bad_request", message: "there was no question to read")
    }
    try reply(to: question)
} catch let why as Failure {
    say(Refusal(error: .init(code: why.code, message: why.message)))
    exit(1)
} catch {
    say(Refusal(error: .init(code: "refused", message: error.localizedDescription)))
    exit(1)
}
