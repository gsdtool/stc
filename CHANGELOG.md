# Changelog

All notable changes to bop are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and bop uses
[Semantic Versioning](https://semver.org/): the command line, the template naming, the template
functions, the output lines and the exit codes are its public interface.

## [Unreleased]

### Added

- Insert templates: `<file>@<anchor>.tmpl` inserts its text into an existing file above the line
  with the marker `bop:<anchor>`, with the marker's indentation and line ends. The run is refused
  when the file or marker is missing, the marker is not unique, or the text is already there.
- `updated <path>` lines for the files a run changes.
- `-version` flag.
- Help text with the flags; `-h` prints it to stdout.
- An example project and kind in `examples/`.

### Changed

- A failed write also restores the files the run updated; its message says the changes of the run
  are undone.
