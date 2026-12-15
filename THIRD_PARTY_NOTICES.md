# Third-Party Notices

DJI4SIM contains code derived from the upstream VoHive project via the DJOneHub project and retains the license and required notices provided in the repository root [`LICENSE`](LICENSE):

```text
Required Notice: Copyright iniwex5 (https://github.com/iniwex5/vohive)
Required Notice: Copyright 2026 云桥信息技术工作室 (DJI4SIM modifications)
```

## Project Copyright

- DJI4SIM modifications: Copyright (C) 2026 云桥信息技术工作室
- Upstream origin: DJOneHub, derived from VoHive by iniwex5
- Project copyright and derivative-work statement: [`COPYRIGHT`](COPYRIGHT)

## Release Runtime

The macOS release package includes **libusb 1.0.30**, distributed under the GNU Lesser General Public License, version 2.1 or later.

- Project: <https://libusb.info/>
- Source: <https://github.com/libusb/libusb/releases/tag/v1.0.30>
- License text in the release package: `licenses/libusb-COPYING`

## Vendored Source Dependencies

The source repository includes vendored dependencies under `third_party/` so the versions used by DJI4SIM remain reproducible. Their original copyright notices and license texts are retained in the corresponding directories.

| Component | License file |
| --- | --- |
| euicc-go | `third_party/euicc-go/LICENSE` |
| uicc-go | `third_party/uicc-go/LICENSE` |
| quectel-qmi-go | `third_party/quectel-qmi-go/LICENSE` |
| strftime | `third_party/strftime/LICENSE` |
| pkg/errors | `third_party/pkg-errors/LICENSE` |
| golang.org/x/sys | `third_party/x-sys/LICENSE` |
| golang.org/x/text | `third_party/x-text/LICENSE` |
| multierr | `third_party/multierr/LICENSE.txt` |

Dependencies fetched through Go modules retain their own licenses and copyright notices. This file is informational and does not replace any component's full license text.

## Optional External Runtime Downloads

DJI4SIM does not bundle a Clash/mihomo core or Wintun driver. The optional Windows installer script can download these components after the user explicitly runs it:

- mihomo (Clash.Meta) v1.19.35 — GPL-3.0; upstream: <https://github.com/MetaCubeX/mihomo>
- Wintun 0.14.1 — source under GPL-2.0; prebuilt signed DLLs are released under Wintun's separate Prebuilt Binaries License included in the official archive; upstream: <https://www.wintun.net/>

The download script verifies the pinned SHA-256 values shown in the script before installing the binaries and copies license files found in the upstream archives. The user is responsible for reviewing and complying with the applicable licenses.
