# Third-party notices for the replay tests

`replay_test.go` and `simrows_test.go` (build tag `zvtrows`, test code only, never in the plugin artifact) replay the frames and message
order of three public ZVT terminal simulators. Their sources were read; none was run. What comes from each:

| Source | Commit | Licence | What is used |
|---|---|---|---|
| Portalum/Portalum.Zvt, `src/Portalum.Zvt.TerminalSimulator/Program.cs` | ed877cb180a626316b4cbd3c91481b48bcd33b31 | MIT | Frames, byte for byte |
| kaplanerkan/kotlin-zvt-library, `panda-zvt-simulator` | 3f5ca86bab01c61442c66ed9ecedda60c46b3633 | MIT | Frames, built as its builders build them |
| minlux/zvt, `zvt_simulator` | 7904a3dd6c27ad8fa9a65101fd234f9b35e17978 | Apache-2.0 | The order of messages only; field bytes are encoded by this repo's test |

Changes: the frames are written as Go byte slices; faults (closed socket, silence, a stalled answer) are added by the test and marked as such
in its log. No source file of these projects is copied.

## Portalum/Portalum.Zvt (MIT)

MIT License

Copyright (c) 2021 Portalum

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

## kaplanerkan/kotlin-zvt-library (MIT)

MIT License

Copyright (c) 2026 Erkan Kaplan

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

## minlux/zvt (Apache-2.0)

Licensed under the Apache License, Version 2.0; the full text is in `LICENSE-APACHE-2.0-minlux-zvt.txt`. The project has no NOTICE file
(checked at the commit above).
