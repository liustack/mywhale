import Foundation

/// The link that hands paths to mywhale, which reads it in cmd/mywhale/link.go.
/// Everything but letters, digits and - . _ ~ / is escaped, so no name of a file
/// can be taken for another part of the link.
func link(to paths: [String]) -> URL? {
    // More than mywhale takes, and it says so. Cut short because nobody
    // promises how long a link may be.
    let most = 200
    var plain = CharacterSet(charactersIn: "a"..."z")
    plain.formUnion(CharacterSet(charactersIn: "A"..."Z"))
    plain.formUnion(CharacterSet(charactersIn: "0"..."9"))
    plain.insert(charactersIn: "-._~/")
    let parts = paths.prefix(most).compactMap { $0.addingPercentEncoding(withAllowedCharacters: plain).map { "path=" + $0 } }
    return parts.isEmpty ? nil : URL(string: "mywhale://add?" + parts.joined(separator: "&"))
}
