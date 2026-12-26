import Cocoa
import FinderSync

/// "Give to a Whale…" in Finder's shortcut menu, for the files and folders that
/// are selected. This runs in a sandbox, reads no file and decides nothing: it
/// opens a link that names what was selected, and mywhale does the rest
/// (docs/internals/architecture.md).
///
/// It draws no badges, so nothing here implements requestBadgeIdentifier or
/// beginObservingDirectory, which Finder calls for every file and folder it shows.
final class Menu: FIFinderSync {
    override init() {
        super.init()
        // Finder asks for a menu only within these folders. Set once: Finder
        // starts over with every change.
        FIFinderSyncController.default().directoryURLs = [URL(fileURLWithPath: "/")]
    }

    override func menu(for kind: FIMenuKind) -> NSMenu? {
        guard kind == .contextualMenuForItems, !selected.isEmpty else { return nil }
        let menu = NSMenu(title: "")
        let item = menu.addItem(withTitle: NSLocalizedString("give", comment: ""), action: #selector(give(_:)), keyEquivalent: "")
        item.image = Self.whale
        return menu
    }

    @objc func give(_ item: NSMenuItem) {
        if let url = link(to: selected) { NSWorkspace.shared.open(url) }
    }

    private var selected: [String] {
        (FIFinderSyncController.default().selectedItemURLs() ?? []).map(\.path)
    }

    /// A template, 16 points, as the pictures of Finder's own items.
    private static let whale: NSImage? = {
        let image = Bundle.main.image(forResource: "MenuTemplate")
        image?.isTemplate = true
        return image
    }()
}
