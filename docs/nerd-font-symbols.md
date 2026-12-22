# Nerd Font and plain symbols

Look up a symbol by where it appears in Critty.  The two display columns show the same state with `nerd_fonts` on and off.  If your font shows an empty box in the Nerd Font column, the code point identifies the glyph.  Examples omit colors and alignment padding.  See [Nerd Font detection](configuration.md#nerd-font-detection) to select a mode.

## Forms and rankings

The ranking handle shows which moves the current item allows.  Radio groups and rankings use the same colored bracket pieces (`⎛`, `⎜`, `⎝`) in both modes.

| Meaning | Nerd Font on | Nerd Font off | NF code point |
| --- | --- | --- | --- |
| Form labels and select-all consent counts | `Consent` | `▐Consent▌` | `U+E0B6`, `U+E0B4` |
| Fixed ranking item | `` | `▣` | `U+F456` |
| Move within the current level | `󰧈` | `↕` | `U+F09C8` |
| A change of nesting depth is also available | `` | `✥` | `U+F0B2` |
| Unchecked box; select-all with nothing selected | `󰄱` | `☐` | `U+F0131` |
| Checked box; select-all with every item selected | `󰄲` | `✓` | `U+F0132` |
| Select-all with some items selected | `󰡖` | `⊟` | `U+F0856` |
| Unselected radio choice | `󰄰` | `○` | `U+F0130` |
| Selected radio choice | `󰐾` | `●` | `U+F043E` |
| Text answer | `` | `✎` | `U+EA73` |
| Answers list, pending | `󰄰` | `○` | `U+F0130` |
| Answers list, missing required answer | `` | `⚠︎` | `U+EA6C` |
| Answers list, answered | `` | `✓` | `U+EAB2` |
| Progress counter, all checks complete | `󰄲` | `☑` | `U+F0132` |

## Comments and review navigation

A comment icon can stand for a count, introduce an author, or decorate a tab label.  Keyboard hints on buttons are the same in both modes.

| Meaning | Nerd Font on | Nerd Font off | NF code point |
| --- | --- | --- | --- |
| Comment count or open thread in either gutter, Files, or file tabs | `` | `💬` | `U+EA6B` |
| Resolved thread in the right gutter or ordinary resolved thread in Files and file tabs | `󰅿` | `✅` | `U+F017F` |
| PR thread or open Ask AI discussion in Files or file tabs (purple) | `󰟷` | `🗨︎` | `U+F07F7` |
| Resolved Ask AI-only discussion in Files or file tabs (purple) | `` | `✓` | `U+EAB2` |
| Inline comment thread | `` | `💬` | `U+EAC7` |
| Another author's comment or reply | ` Sam` | `💬 Sam` | `U+EA6B` |
| Your own comment or reply | ` Sam` | `✏️ Sam` | `U+EA73` |
| Add a comment in the gutter | `` | `⊞` | `U+F0FE` |
| Resolve an open thread | `󰄱 Resolve` | `☐ Resolve` | `U+F0131` |
| Resolved thread | `󰅿 Resolved` | `✅ Resolved` | `U+F017F` |
| Comment whose source has drifted | ` drifted` | `drifted` | `U+EA6C` |
| Files tab | ` Files` | `Files` | `U+EAF7` |
| Comments tab (open threads in the current file) | ` Comments (2)` | `Comments (2)` | `U+EA6B` |
| Outline tab or pane | ` Outline` | `Outline` | `U+EB86` |
| Story tab | ` Story` | `📖 Story` | `U+F405` |

### Thread marks in the Files gutter and file tabs

| Contents of one displayed thread | Open | Resolved |
| --- | --- | --- |
| Ask AI only, with or without an agent reply | Purple bubble | Purple check |
| Comment imported from GitHub, including pending comments | Purple bubble | Purple bubble |
| PR draft comment | Purple bubble | Purple bubble |
| Ask AI linked to a GitHub comment or PR draft | Purple bubble | Purple bubble |
| Ordinary review comment | Comment bubble | Green checked bubble or checked box |

In an Ask AI-only thread, Resolved means the reviewer considers the AI discussion settled.  Resolve changes the bubble to a check.  A normal agent reply to a resolved thread reopens it and restores the bubble so the reviewer can consider the new information.

Once the thread includes a GitHub comment or PR draft, Resolve tracks the PR review comment.  The thread keeps the purple bubble in either state.  The Comments tab counts this discussion once while the PR thread is open.  The Ask AI counter in Submit separately tracks questions awaiting a reply.

Each file shows one mark of each applicable kind.  A file with an open PR thread and a separate resolved Ask AI-only thread can show both a purple bubble and a purple check.  In a narrow gutter or tab, resolved marks disappear before open ones.  A bubble shared by open and resolved threads keeps its open priority.  Marks are always shown whole in both font modes.

## Headers, tabs and buttons

The plain header uses spacing and background colors to separate sections.  The whitespace-ignore marker `↹` is the same in both modes.

| Meaning | Nerd Font on | Nerd Font off | NF code point |
| --- | --- | --- | --- |
| Project | ` demo` | `▱ demo` | `U+EB30` |
| Topic | ` Review` | `◇ Review` | `U+F412` |
| Branch in the path header | ` main` | `⎇ main` | `U+F418` |
| Branch after the file-tree root | `( main)` | `(main)` | `U+F418` |
| Staged changes | ` staged` | `▣ staged` | `U+EBD4` |
| Unstaged changes | ` unstaged` | `▢ unstaged` | `U+EBD2` |
| Other diff scope | ` diff` | `± diff` | `U+F440` |
| Unified layout | `Diff:󰯋` | `Diff:▤` | `U+F0BCB` |
| Split layout | `Diff:` | `Diff:◨` | `U+EB56` |
| Reveal omitted lines below the upper hunk | `▐󰞖▌` | `▐↧▌` | `U+F0796` |
| Reveal omitted lines above the lower hunk | `▐󰞙▌` | `▐↥▌` | `U+F0799` |
| Hosting terminal or multiplexer | ` tmux` | `◫ tmux` | `U+EBC8` |
| Current line and source line count | ` 5:100` | `L 5:100` | `U+E0A1` |
| Watch enabled | ` Watch: on` | `Watch: on` | `U+EA70` |
| Footer toggle off | `` | `☐` | `U+F204` |
| Footer toggle on | `` | `☑︎` | `U+F205` |
| Image previews unavailable | `` | `⚠︎` | `U+EABD` |
| Left-pointing header or tab edge | `` | `▐` | `U+E0B2` |
| Right-pointing header or tab edge | `` | `▌` | `U+E0B0` |
| Thin divider before header controls | `` | No divider glyph | `U+E0B3` |
| Thin divider after diff scope | `` | No divider glyph | `U+E0B1` |
| Syntax label in the file header | ` Markdown` | `· Markdown` | `U+E0B3` |
| Left edge of the Help demo badge | `` | `▐` | `U+E0B6` |
| Right edge of the Help demo badge | `` | `▌` | `U+E0B4` |
| Help demo badge, narrow form | ` Demo` | `⚠︎ Demo` | `U+EA6C` |
| Submit review | ` Submit` | `Submit` | `U+EC0F` |
| Close viewer from the header | `󰈆 Close` | `Close` | `U+F0206` |
| Close button in a dialog title | `` | `x` | `U+EA76` |
| Dialog action (also Cancel or Abort) | ` Close` | `Close` | `U+EA76` |
| Go back | ` Back` | `Back` | `U+EA9B` |
| Go forward | ` Forward` | `Forward` | `U+EA9C` |
| Save edits | ` Save` | `Save` | `U+EB4B` |
| Copy selection | ` Copy text` | `Copy text` | `U+EBCC` |
| Copy the contents of a Markdown fence | `` | `▐Copy▌` | `U+E0B6`, `U+F0C5`, `U+E0B4` |
| Before the language label on a Markdown fence | `` | Horizontal rule | `U+E0B3` |
| After the language label on a Markdown fence | `` | Space | `U+E0B1` |
| Before a Markdown image label | `` | `!` | `U+F03E` |
| End of a source file | `` | `☒` | `U+F05E` |
| Jump to a location | ` Go` | `Go` | `U+EA94` |
| Open in an editor | ` Open` | `Open` | `U+EA73` |
| Open in an external application | ` Open` | `Open` | `U+EB14` |
| Delete a comment or reply | ` Delete comment` | `Delete comment` | `U+EA81` |
| Suggest a change | ` Suggest` | `Suggest` | `U+EA61` |

## Search

Incremental search shows its controls on the border of the search prompt.  In narrow panes they shrink to the icon alone.  The project Search form shows case handling and match mode on one bar, divided as the footer is.  The case mark is plain when a search matches case and struck through when case is ignored.  For smart case the capital is underlined, since a capital in the query is what makes it match case.  The Ignored control appears in the lower-right border of the Files and Search sidebar, with a gray hidden state and a green shown state.

| Meaning | Nerd Font on | Nerd Font off | NF code point |
| --- | --- | --- | --- |
| Cancel and return to where the search started | `` | `⟲` | `U+F0E2` |
| Case handling in a search | `󰬴` | `Aa` | `U+F0B34` |
| Smart case in a search | `󰬶` | `Aa` with `A` underlined | `U+F0B36` |
| Edit the query | `` | `✎` | `U+EA73` |
| Search scope in Files | `󰭎 file` | `🔭file` | `U+F0B4E` |
| Keep the match and close the search | `` | `×` | `U+EA76` |
| Case handling and match mode in the Search form | `󰬴  Regexp` | `Aa/Regexp` | `U+F0B34`, `U+E0BB` |
| Ignored files hidden | `Ignored: 󰛑 ` | `Ignored: hidden` | `U+F06D1` |
| Ignored files visible | `Ignored: 󰈈 ` | `Ignored: shown` | `U+F0208` |

## File tree and Git status

A plain file row keeps the filename.  Both modes keep the unread dot `●`, the trailing slash on directories, and the change counts when shown.  The file type examples below show the prefix together with the name.

| Meaning | Nerd Font on | Nerd Font off | NF code point |
| --- | --- | --- | --- |
| Collapsed directory | ` src/` | `▸ src/` | `U+EA83` |
| Expanded directory | ` src/` | `▾ src/` | `U+EAF7` |
| Added or untracked | `` | `A` | `U+EADC` |
| Modified | `` | `M` | `U+EADE` |
| Deleted | `` | `D` | `U+EADF` |
| Renamed | `` | `R` | `U+EAE0` |
| Overall review comments | ` Overall comments` | `Overall comments` | `U+EA6B` |
| Other file | ` notes.txt` | `notes.txt` | `U+EA7B` |
| Binary file | ` data.bin` | `data.bin` | `U+EAE8` |
| Supported image or SVG | ` logo.png` | `logo.png` | `U+EAEA` |
| Configuration or build file | ` Makefile` | `Makefile` | `U+E615` |
| JSON | ` data.json` | `data.json` | `U+E60B` |
| Markdown | ` README.md` | `README.md` | `U+F48A` |
| Go | ` main.go` | `main.go` | `U+E627` |
| Python | ` main.py` | `main.py` | `U+E73C` |
| Rust | ` lib.rs` | `lib.rs` | `U+E7A8` |
| Ruby | ` task.rb` | `task.rb` | `U+E739` |
| JavaScript | ` app.js` | `app.js` | `U+E781` |
| TypeScript | ` app.ts` | `app.ts` | `U+E628` |
| Shell | ` setup.sh` | `setup.sh` | `U+E691` |
| C | ` main.c` | `main.c` | `U+E649` |
| C++ | ` main.cpp` | `main.cpp` | `U+E646` |
| Java | ` Main.java` | `Main.java` | `U+E66D` |
| HTML | ` index.html` | `index.html` | `U+E60E` |
| CSS | ` style.css` | `style.css` | `U+E614` |
| Other recognized source file | ` init.el` | `init.el` | `U+EAE9` |

## Document outline

Code entries keep their language's declaration label in plain mode.  With Nerd Fonts, the icon conveys the declaration kind and the entry uses the short name when available.

| Meaning | Nerd Font on | Nerd Font off | NF code point |
| --- | --- | --- | --- |
| Markdown heading | ` Setup` | `Setup` | `U+F48A` |
| Function (Go) | `󰊕 New` | `func New` | `U+F0295` |
| Method (Go) | ` (*Server) Run` | `func (*Server) Run` | `U+EA8C` |
| Class (Python) | ` Server` | `class Server` | `U+EB5B` |
| Struct (Go) | ` Server` | `type Server` | `U+EA91` |
| Interface (Go) | ` Reader` | `type Reader` | `U+EB61` |
| Enum (Rust) | ` State` | `enum State` | `U+EA95` |
| Module (Rust) | ` parser` | `mod parser` | `U+EA8B` |
| Constant (Emacs Lisp) | ` limit` | `defconst limit` | `U+EB5D` |
| Variable (Emacs Lisp) | ` mode` | `defvar mode` | `U+EA88` |

## Markdown links and images

The weather icon after a remote image label shows its download state.  In plain mode, a blocked image and an allowed image that has not loaded yet share the same cloud.
When a local image fails to load, a warning appears after its label.

| Meaning | Nerd Font on | Nerd Font off | NF code point |
| --- | --- | --- | --- |
| External web link | `` | `↗` | `U+F465` |
| Remote image allowed, not loaded | `󰅣` | `☁︎` | `U+F0163` |
| Remote image outside the allowlist | `󰅤` | `☁︎` | `U+F0164` |
| Remote image loaded | `󰖙` | `☀︎` | `U+F0599` |
| Remote image download failed | `󰼯` | `⛈︎` | `U+F0F2F` |
| Local image preview failed | `` | `⚠︎` | `U+EA6C` |
| Obsidian block ID bookmark | `█^block█` | `▐█^block█▌` | `U+E0B2`, `U+E0D2` |
| Open the focused link, in link navigation | `` | `↗` | `U+F465` |
| Copy the focused link's URL, path, or reference | `` | `URL` | `U+F0C1` |
| Copy the focused link's text | `` | `Copy` | `U+EBCC` |
| Leave link navigation | `` | `×` | `U+EA76` |
| Empty HTML anchor bookmark (`id` or `name`) | `█#name█` | `▐█#name█▌` | `U+E0B2`, `U+E0D2` |

In the bookmark examples, `█` represents a space filled with the bookmark's background color.

## Markdown callouts

Look up the type inside `[!TYPE]`.  Aliases on the same row share a symbol.  The title and color help distinguish callouts that share a plain symbol.

| Meaning | Nerd Font on | Nerd Font off | NF code point |
| --- | --- | --- | --- |
| NOTE or unrecognized type | `` | `✎` | `U+EA73` |
| ABSTRACT, SUMMARY, TLDR | `` | `≡` | `U+EAC0` |
| INFO | `` | `i` | `U+EA74` |
| TODO | `󰄱` | `☐` | `U+F0131` |
| TIP, HINT | `` | `*` | `U+EAF2` |
| IMPORTANT | `` | `!` | `U+F50A` |
| SUCCESS, CHECK, DONE | `` | `✓` | `U+EAB2` |
| QUESTION, HELP, FAQ | `` | `?` | `U+EB32` |
| WARNING, ATTENTION | `` | `!` | `U+EA6C` |
| CAUTION | `` | `!` | `U+F46E` |
| FAILURE, FAIL, MISSING | `` | `×` | `U+EA87` |
| DANGER, ERROR | `󱐋` | `!` | `U+F140B` |
| BUG | `` | `!` | `U+EAAF` |
| EXAMPLE | `` | `≡` | `U+EB17` |
| QUOTE, CITE | `` | `❝` | `U+EB33` |
