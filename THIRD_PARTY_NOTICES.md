# Third-party notices

Lean's source code is licensed under the MIT License. Its conformance corpus
contains unmodified documents from other open-source projects.

## LibreOffice

Files under `testdata/fixtures/ooxml/libreoffice` come from LibreOffice core at
commit `de05db21dfd4708df2a39f2a77fa5a97de17102c`. LibreOffice provides these
files under the Mozilla Public License 2.0. Their source paths and local names
are recorded in the directory's `SOURCE.md`.

## python-docx

Files under `testdata/fixtures/ooxml/python-docx` come from python-docx at
commit `e45454602b53e8e572b179ccf1c91093ec9f4ed7`. python-docx provides these
files under the MIT License. Their coverage and source are recorded in the
directory's `SOURCE.md`.

## Markdown specifications

The CommonMark 0.31.2 corpus and the published GFM 0.29 extension examples
are distributed under Creative Commons Attribution-ShareAlike 4.0.
Their sources and authors are recorded in the conformance corpus's SOURCE.md.

## bluemonday

The unsafe-attributes fixture comes from bluemonday v1.0.27 under the
BSD 3-Clause license. Its license is retained beside the Markdown fixtures.

## DOCX round-trip fixtures

The unmodified documents in `testdata/fixtures/ooxml/reference` come from
Apache POI (Apache 2.0), LibreOffice core (MPL 2.0), mammoth.js (BSD 2-Clause)
and docx-rs (MIT). [SOURCE.md](testdata/fixtures/ooxml/reference/SOURCE.md)
lists each upstream file and revision. Each project directory includes its
license. The POI directory also includes the Apache NOTICE.
