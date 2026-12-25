// Package update keeps the installed app up to date. It looks for a newer
// version, downloads and checks it, keeps it aside, and replaces the app when
// the user agrees and the caller says that nothing is running. It knows
// nothing of whales, tasks or the database.
//
// What must hold before a version is installed:
//
//   - The update information is signed with our own key (Ed25519), whole: the
//     version, the address, the digest and the notes. HTTPS alone is not
//     trusted.
//   - The archive has the size and the SHA-256 that the information gives.
//   - The app in it has the same identifier, the version announced, and is
//     signed by the developer of the installed app (SameSigner).
//   - It is newer than the installed one. There is no way back to an older
//     version but the one below.
//
// All of it is checked again right before the swap, by the version that is
// already installed.
//
// Replacing the app is done by a helper, the same program started with
// another argument. It waits for the app to quit and exchanges the two bundles
// in one step of the file system, so there is a whole app in place at every
// moment. Then it opens the new version and watches it. If that ends before
// it calls Launch.Confirm, the helper puts the data and the old version back
// and opens that. No user has to find out that an app does not start.
//
// What others do, and why this is not one of theirs:
//
//   - Sparkle is the standard for native apps and checks as much. It needs
//     its framework and helper programs inside the app and an Objective-C
//     bridge, and it does not put an old version back.
//   - mygo has an updater. Tried on 2026-12-25 with v1.0.0-beta.15, it
//     installs an app signed by someone else as long as the archive has the
//     right key, swaps with two renames, and puts a version that crashes back
//     only when the user opens the app once more. All three are inside its
//     Install, with no place to add to them.
//
// The state is a small file beside the database and not in it, because the
// database is one of the things that go back.
package update
