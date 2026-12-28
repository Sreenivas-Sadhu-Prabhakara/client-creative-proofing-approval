# Client Creative Proofing & Approval

Part of **Open MSME**, a catalog of free, open-source tools for micro and small businesses in India and the Philippines: <https://sreenivas-sadhu-prabhakara.github.io/openmsme/>

A single binary that gives each client contact a review link for an asset. On that link they pin comments on the exact spot of the exact version, then approve it or ask for changes. Every version, link, comment, resolution and decision is kept in an append-only, SHA-256 hash-chained record. The WhatsApp message telling a client that a version is ready is written for you, with a `wa.me` link that opens WhatsApp on your own phone. You press send there. The tool sends nothing.

## What it does

Feedback on creative work arrives across WhatsApp, email and screenshots. "Approved" in a chat then gets stretched to cover a file the client never saw. This tool keeps it in one place:

- **Assets and versions.** Upload a PNG, JPEG, GIF, WebP, MP4, WebM or PDF as version 1, 2, 3 and so on. Each file is stored under the SHA-256 of its bytes, its *fingerprint*. Uploading a file byte-for-byte identical to the latest version is refused. Going back to an older file is allowed, and it is marked as the same file as that version.
- **Review links, one per contact.** Each link opens one asset and nothing else. A link can be revoked, and it stops working at once.
- **Pinned comments.** On a picture the client taps the spot. On a video they pause and pin to the current time. On a PDF they give the page. The studio marks each comment resolved, with a note. Comments on an old version stay open when a new version arrives, and the tool says so.
- **Recorded decisions.** "Approve" or "Ask for changes" applies to the latest version only. It carries that version's fingerprint and the number of comments still open at that moment. If a newer version was uploaded while the client's page was open, their click is refused, the page reloads onto the new version and their "I have looked at this version" tick is cleared, so a decision is never recorded against something they did not see. Before recording, the server re-reads the stored file to confirm it still matches its fingerprint.
- **Status that is always about the latest version.** An approval of version 2 never makes version 3 read as approved. Each reviewer's latest decision counts once, where a reviewer is a name typed through a link, with case, spacing and punctuation ignored. Two different names through one link ("Asha Rao" and "Asha") count as two reviewers, and the asset says so beside its status. A request for changes from one reviewer outweighs another's approval. Contacts who have not decided are named.
- **WhatsApp, prepared, not sent.** For each link with a number the tool writes the next message: either the review request, or a receipt of exactly what was recorded. "Open in WhatsApp" fills it in on your device. "I have sent it" is your own statement, recorded as such and tied to the version the message was about.
- **Record & checks.** One button re-walks the hash chain and re-hashes every stored file. It names the entry where the chain breaks and any file that is missing or changed. While the chain does not verify, nothing more can be added. You can download the whole record as JSON, and print an asset's record.

## Who it's for

Digital agencies, freelance designers and video editors in India and the Philippines who send work to clients for sign-off. The studio runs it on its own computer.

## How it could mislead you, and what it does about it

| Risk | What the tool does | Test |
| --- | --- | --- |
| An approval of one version reads as approval of a later one, or a client approves from a stale page | Status is always about the latest version. A decision must name the version and fingerprint the page showed, and is refused (409) otherwise. An earlier approval is shown as "does not cover version N" | `TestApprovalIsOfOneVersionOnly`, `TestFullReviewFlow` |
| A WhatsApp message shown as sent when it was only prepared, or sent to the wrong person | Preparing writes nothing. Only "I have sent it" records a send, and it is refused if a newer version arrived since. Numbers typed without + are read under one country's rule, and a number that fits the *other* country's local form is refused rather than guessed. The number is shown back as +91 / +63 beside the button | `TestPreparedIsNotSent`, `TestPhoneNumbers`, `TestMessagePreparedThenMarked` |
| The approved file is not the file that was reviewed (changed or replaced on disk) | Files are stored by SHA-256. A decision re-hashes the file first and is refused on a mismatch. Verify reports missing or changed files. A missing file shows an error on the review page, not a blank | `TestDecisionNeedsTheFileToMatch`, `TestAlteredFileBlocksApproval` |
| The record is edited afterwards (who approved, when, what) | Hash chain with a version tag (`proof-entry-v1`). Verify names the entry where it breaks. Writes are refused while broken | `TestTamperIsFoundAndBlocksWrites` |
| Feedback on an earlier version disappears when a new version is uploaded | Open comments on all versions are counted and shown. Each decision records how many were open | `TestOpenCommentsCarryAcrossVersions` |
| One person's approval hides another's objection, or a revoked or leaked link keeps working | Each reviewer's latest decision counts once (one typed name through one link), and "changes" outweighs "approved". Two names standing through one link are pointed out. Revocation is immediate. A link reaches only its own asset, and the review face cannot reach the studio's pages or API | `TestReviewersStandingDecisions`, `TestRevokedLinkStops`, `TestShareCarriesReviewPagesOnly`, `TestStudioAnswersThisComputerOnly` |
| A damaged data file opens as an empty record | Empty, cut-off or unreadable files are refused with what to do. Memory changes only after a save succeeds | `TestDamagedDataFileIsRefused`, `TestFailedWriteChangesNothing` |

## The named rules it implements

No statute or regulation governs creative proofing, and this tool implements none. It does follow these published formats and conventions:

| Rule | Where it is used | Source (checked 29 Dec 2026) |
| --- | --- | --- |
| Click-to-chat links are `https://wa.me/<number>` with the full number in international format, digits only (no +, zeros, brackets or dashes), and an optional URL-encoded `?text=` | `internal/proof/phone.go` `WhatsAppURL` | WhatsApp Help Center, "How to use click to chat": <https://faq.whatsapp.com/5913398998672934> |
| Indian mobile numbers are 10 digits starting 6, 7, 8 or 9; country code +91 | `NormalisePhone`, default country IN | Secondary source only: Wikipedia, "Mobile telephone numbering in India", <https://en.wikipedia.org/wiki/Mobile_telephone_numbering_in_India>. I did not find the DoT plan stating it. Anything else can be typed with + and the country code |
| Philippine mobile numbers are 10 digits starting 9, written domestically with a trunk 0 (09XX XXX XXXX); country code +63 | `NormalisePhone`, default country PH | Secondary source only: Wikipedia, "Telephone numbers in the Philippines", <https://en.wikipedia.org/wiki/Telephone_numbers_in_the_Philippines>. I did not find the NTC plan |
| India Standard Time is UTC+05:30 and Philippine Standard Time is UTC+08:00, neither with daylight saving | Times written into WhatsApp receipts | Not looked up separately; widely known. The page itself shows times in the viewer's own clock with the zone named |

**This tool's own reading rule** (not a published rule): without +, India accepts only the bare 10 digits or 91 + 10 digits, and the Philippines accepts only 09 + 9 digits or 639 + 9 digits. With +, a 0 straight after +91 or +63 is refused (WhatsApp asks for no zeroes), and +91 must be followed by exactly 10 digits. A bare Indian 10-digit number starting with 9 is also a valid Philippine number without its 0, and 0 + an Indian mobile number looks like a Philippine 09 number. So each country refuses the form that could be the other's.

## Install and run

Needs Go 1.25 or later. Standard library only.

```sh
go build -o proofing .
./proofing -addr 127.0.0.1:20238 -data ./client-creative-proofing-approval-data.json
# then open http://127.0.0.1:20238
```

To let clients on the same network open their links:

```sh
./proofing -addr 127.0.0.1:20238 -share-addr 0.0.0.0:25238 -data ./client-creative-proofing-approval-data.json
```

Then, under **Settings & sharing**, type the address clients use, for example `http://192.168.1.20:25238`. The share address serves the review pages and nothing else. The studio address answers only requests from this computer that name it as the host. That check blocks other machines, DNS-rebinding pages and cross-site form posts.

To reach clients outside your network you need a tunnel or a server of your own. This tool provides neither and never connects to the internet. **Point a tunnel at the share address only.** A tunnel pointed at the studio address would be refused by its Host check. If you rewrote the Host header to get past that, you would expose the whole studio.

Tests: `gofmt -l .`, `go vet ./...`, `go test ./...`.

## Where the data is, and who can read it

- `-data` is one JSON file holding settings and the whole record: asset titles, client and contact names, WhatsApp numbers, review-link codes, comments and decisions. It is written atomically with mode 0600, so it is readable by your operating-system user (and by an administrator of the machine).
- Uploaded files are in a folder beside it named `<data file>.files/`, each named by its SHA-256, also mode 0600.
- Anyone who holds a review link and can reach the share address sees that one asset: its versions, all comments on it including the names other reviewers typed, and the decisions. They never see phone numbers, other links, or other assets.
- No logs contain names, numbers or link codes. The export is named `proofing-record.json`.
- Back up the data file **and** its files folder together. A record without its files folder shows every version as missing.

## Scope and accuracy: what it does not do

- **It does not send anything.** No WhatsApp, SMS or email leaves the tool. "Marked sent" means you said you sent it.
- **A decision is not a signature.** It records the name the reviewer typed, through the link they used, at the tool's clock time, with the file's fingerprint. Anyone holding the link can type any name. Whether that is enough evidence for your contract is for you and your lawyer. The tool makes no claim under any electronic-signature or evidence law.
- **Tamper-evident, not tamper-proof.** The chain shows the file was not edited without the hashes being recomputed. Someone with the file and this source could rewrite the chain from the changed point onwards, and entries cut off the end of the file (the newest decision, say) leave a chain that still verifies. The downloaded record, or a client's screenshot of their receipt with its entry number and hash, is what catches that.
- **Who must approve is not modelled.** The tool shows each contact's decision and who has not decided. It does not know whose approval your contract requires.
- **No cross-device sync.** One studio computer holds the record. There is no cloud, no accounts and no multi-user studio.
- Files over 300 MiB, and other formats (MOV, SVG, AI, PSD, HEIC), are refused. SVG and HTML are refused on purpose because they can carry script. Pins on a picture need a mouse or touch. Keyboard users can still comment on the whole version.
- Two people deciding at the same second are serialised by the server, and both are kept in the record.

## Licence

MIT. See `LICENSE`.
