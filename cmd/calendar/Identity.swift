import Foundation
import Security

private let anyImage = UnsafeMutableRawPointer(bitPattern: -2) // RTLD_DEFAULT

/// Has macOS take this process for what it is. A program that was started by
/// another counts as part of that one, and so would MyWhale get the permission,
/// with all that it starts. The process puts itself in its own place, with the same
/// input, output and number, and says that nobody answers for it.
func standAlone() throws {
    typealias Responsible = @convention(c) (pid_t) -> pid_t
    typealias Disclaim = @convention(c) (UnsafeMutablePointer<posix_spawnattr_t?>, Int32) -> Int32
    guard let whose = dlsym(anyImage, "responsibility_get_pid_responsible_for_pid"),
          let disclaim = dlsym(anyImage, "responsibility_spawnattrs_setdisclaim") else {
        throw Failure(code: "identity", message: "this macOS does not let a program answer for itself")
    }
    if unsafeBitCast(whose, to: Responsible.self)(getpid()) == getpid() { return }
    let again = "MYWHALE_CALENDAR_AGAIN"
    guard getenv(again) == nil, let path = Bundle.main.executablePath else {
        throw Failure(code: "identity", message: "macOS takes this program for a part of the one that started it")
    }
    setenv(again, "1", 1)
    var attributes: posix_spawnattr_t?
    posix_spawnattr_init(&attributes)
    posix_spawnattr_setflags(&attributes, Int16(POSIX_SPAWN_SETEXEC))
    guard unsafeBitCast(disclaim, to: Disclaim.self)(&attributes, 1) == 0 else {
        throw Failure(code: "identity", message: "macOS does not let this program answer for itself")
    }
    var arguments: [UnsafeMutablePointer<CChar>?] = [strdup(path), nil]
    let failed = posix_spawn(nil, path, nil, &attributes, &arguments, environ)
    throw Failure(code: "identity", message: "starting again failed: \(String(cString: strerror(failed)))")
}

/// Refuses to work for anybody but MyWhale: any program of the user can start this
/// one, a command of a whale too, and would get around the questions MyWhale asks.
/// The name of who may is in the Info.plist. Only a build of a developer has none.
func checkCaller() throws {
    guard let caller = Bundle.main.object(forInfoDictionaryKey: "MyWhaleCaller") as? String, !caller.isEmpty else { return }
    let stranger = Failure(code: "caller", message: "only MyWhale can use this program")
    var wanted = "identifier \"\(caller)\""
    if let team = try ownTeam() {
        wanted += " and anchor apple generic and certificate leaf[subject.OU] = \"\(team)\""
    }
    var requirement: SecRequirement?
    var parent: SecCode?
    guard SecRequirementCreateWithString(wanted as CFString, [], &requirement) == errSecSuccess,
          SecCodeCopyGuestWithAttributes(nil, [kSecGuestAttributePid: getppid()] as CFDictionary, [], &parent) == errSecSuccess,
          let parent, SecCodeCheckValidity(parent, [], requirement) == errSecSuccess else { throw stranger }
}

private func ownTeam() throws -> String? {
    var code: SecCode?
    var still: SecStaticCode?
    var about: CFDictionary?
    guard SecCodeCopySelf([], &code) == errSecSuccess, let code, SecCodeCopyStaticCode(code, [], &still) == errSecSuccess, let still,
          SecCodeCopySigningInformation(still, SecCSFlags(rawValue: kSecCSSigningInformation), &about) == errSecSuccess else {
        throw Failure(code: "identity", message: "this program cannot read its own signature")
    }
    return (about as? [CFString: Any])?[kSecCodeInfoTeamIdentifier] as? String
}
