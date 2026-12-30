# cuttle IEC 61499 for VS Code

For [cuttle](https://github.com/brooksg44/cuttle) projects: event-driven IEC
61499 function blocks as `.fb` text files. Needs the `cuttle` command, version
with `cuttle lsp`.

- **Errors as you type**, in `.fb` files, `cuttle.yaml` and `.st` libraries.
- **Go to definition, hover, completion and outline**, across files, into the
  built-in blocks, and from `POINT := 'Name'` to the manifest.
- **Diagrams** (*cuttle: Show Diagram*): the application, a composite, or a
  block's execution control chart. They follow the text and the cursor, and
  clicking an element goes to its source. Double-click a block to open its type.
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
