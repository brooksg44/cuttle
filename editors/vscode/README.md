# cuttle IEC 61499 for VS Code

For [cuttle](https://github.com/brooksg44/cuttle) projects: event-driven IEC
61499 function blocks as `.fb` text files. Needs the `cuttle` command, version
with `cuttle lsp`.

- **Errors as you type**, in `.fb` files, `cuttle.yaml` and `.st` libraries.
- **Go to definition, hover, completion and outline**, across files, into the
  built-in blocks, and from `POINT := 'Name'` to the manifest.
- **Visual editor** (*cuttle: Open Visual Editor*, or the diagram button above a
  `.fb` file) for the application, composites and execution control charts:
  - Drag a block or state to move it. Drag from pin to pin to connect; pins that
    can't be connected are refused with the reason.
  - *Add block* and *New type*, or double-click an empty spot. Double-click a block
    to open its type.
  - The side panel edits what's selected: name, type, parameters, device, state
    actions, transition conditions, algorithms, and a type's inputs and outputs.
  - Delete, Cmd/Ctrl+Z, Shift+Cmd/Ctrl+Z and Cmd/Ctrl+S work as usual.

  It edits the text file, changing only the lines involved, and follows changes
  you make in the text. While the file has a syntax error it shows the last good
  picture and doesn't edit.
- **Live values** while the project runs: states, event counts and data beside
  the application's lines, and in the diagram.
- **Tests** from `*_test.yaml` in the Testing view.
- **Run Project**, **Open Dashboard** and **New Project...** commands.

If VS Code can't find `cuttle` (common on macOS when started from the Dock), set
`cuttle.cliPath` to the output of `which cuttle`.

`.st` files keep whatever language support you already have; this extension only
adds cuttle's own errors to them, and only inside cuttle projects.

## Develop

    npm install
    npm run check && npm test     # needs VS Code installed, and Go
    npm run package               # cuttle-iec61499.vsix
