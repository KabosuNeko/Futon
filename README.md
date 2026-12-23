<div align="center">

<img src="https://github.com/user-attachments/assets/2b1cd5ba-eb66-4632-82d8-284f7c1e3780" alt="Futon logo" width="160" />

# Futon

### *Đọc manga ngay trong terminal.*

<p>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.26" /></a>
  <img src="https://img.shields.io/badge/Bubble_Tea-v2-ff5f87?style=for-the-badge" alt="Bubble Tea v2" />
  <img src="https://img.shields.io/badge/Kitty-Sixel-d4a259?style=for-the-badge" alt="Kitty and Sixel" />
  <img src="https://img.shields.io/badge/Linux-macOS-1793D1?style=for-the-badge&logo=linux&logoColor=white" alt="Linux and macOS" />
</p>
<p>
  <a href="https://github.com/KabosuNeko/Futon/releases"><img src="https://img.shields.io/github/v/release/KabosuNeko/Futon?style=flat-square&color=d4a259" alt="release" /></a>
  <a href="https://github.com/KabosuNeko/Futon/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KabosuNeko/Futon/ci.yml?style=flat-square&label=tests&color=41cd52" alt="tests" /></a>
  <img src="https://img.shields.io/github/stars/KabosuNeko/Futon?style=flat-square&color=f2b134" alt="stars" />
</p>

Tìm truyện trên 4 nguồn cùng lúc, đọc từng trang hoặc cuộn kiểu webtoon, xuất CBZ.<br/>
**Ảnh vẽ thẳng trong terminal qua Kitty hoặc Sixel, không cần app xem ảnh.**

<img src="https://github.com/user-attachments/assets/783217e8-3a44-481e-8848-6c23c143098d" alt="Futon: danh sách truyện mới cập nhật và ảnh bìa" width="100%" />

[Tính năng](#tính-năng) - [Cài đặt](#cài-đặt) - [Terminal](#terminal) - [Phím](#phím) - [Nguồn](#nguồn) - [Dữ liệu](#dữ-liệu)

</div>

## Tính năng

<table>
<tr>
<td width="50%" valign="top">

#### Tìm kiếm
<img src="https://github.com/user-attachments/assets/0840d5d2-f3c4-4a5e-928d-bfcc3bac8bd5" alt="Kết quả tìm kiếm từ nhiều nguồn" width="100%" />

Gõ là tìm, kết quả từ mọi nguồn về chung một danh sách, nguồn nào chậm không chặn nguồn khác.

</td>
<td width="50%" valign="top">

#### Danh sách chap
<img src="https://github.com/user-attachments/assets/600a632b-a697-45fd-9fbd-28d0ec048fe3" alt="Danh sách chap với dấu đã đọc" width="100%" />

Chap đã đọc có dấu ✓, chap đang đọc dở có nhãn. Gõ số rồi <kbd>Enter</kbd> để nhảy chap.

</td>
</tr>
<tr>
<td width="50%" valign="top">

#### Đọc từng trang
<img src="https://github.com/user-attachments/assets/0d187065-3067-4f69-9166-cf8149696dc0" alt="Đọc từng trang" width="100%" />

<kbd>←</kbd> <kbd>→</kbd> lật trang, <kbd>Shift</kbd> <kbd>↑</kbd> <kbd>↓</kbd> đổi chap. Trang sau và chap sau được tải trước.

</td>
<td width="50%" valign="top">

#### Webtoon
<img src="https://github.com/user-attachments/assets/3385eaaf-51ea-4da1-8675-348682932c1a" alt="Chế độ webtoon" width="100%" />

<kbd>W</kbd>: ảnh vừa chiều ngang, cuộn bằng phím hoặc chuột. Futon nhớ lựa chọn này.

</td>
</tr>
<tr>
<td width="50%" valign="top">

#### Lịch sử
<img src="https://github.com/user-attachments/assets/10836eb0-7130-47ee-ab0f-ca28659c7cc4" alt="Lịch sử đọc" width="100%" />

<kbd>Enter</kbd> mở thẳng chap và trang đang đọc dở. `futon continue` mở luôn truyện đọc gần nhất.

</td>
<td width="50%" valign="top">

#### Yêu thích
<img src="https://github.com/user-attachments/assets/3c0b1163-74d3-4bbc-9260-b1a6ac3507cc" alt="Truyện yêu thích" width="100%" />

<kbd>Ctrl</kbd> <kbd>F</kbd> ở danh sách chap để lưu, gõ chữ để lọc.

</td>
</tr>
</table>

- **Xuất CBZ**: <kbd>Ctrl</kbd> <kbd>E</kbd> một chap, <kbd>Ctrl</kbd> <kbd>A</kbd> cả bộ (có tiến độ, bỏ qua chap đã xuất, <kbd>Esc</kbd> để hủy). File kèm `ComicInfo.xml` (tên truyện, số chap).
- **Bộ lọc**: `/f` lọc theo trạng thái, thể loại và cách sắp xếp. Xuống cuối danh sách là tự tải trang tiếp.
- **Nguồn**: `/src` bật tắt từng nguồn. `/lang vi|en` chọn ngôn ngữ chap MangaDex.
- **Nhiều cửa sổ**: mở bao nhiêu Futon cũng được, lịch sử đọc gộp chung.
- **Tự cập nhật**: `futon update`.

<details>
<summary><b>Video demo</b></summary>

https://github.com/user-attachments/assets/a25e7705-3d54-4031-84ad-4676fae10308

</details>

## Cài đặt

```bash
curl -sSL https://raw.githubusercontent.com/KabosuNeko/Futon/main/install.sh | bash
```

Linux và macOS, amd64 và arm64. Sau đó gõ `futon`.

**Arch Linux**, từ AUR:

```bash
yay -S futon-bin
```

**CachyOS** (CPU x86-64-v3) có thể cài `futon-git` bằng pacman từ [repo kabosu](https://github.com/KabosuNeko/my-arch-repo#dùng-repo).

Cài bằng gói thì cập nhật bằng `yay -Syu` hoặc `pacman -Syu`, không dùng `futon update`.

> [!TIP]
> Cập nhật bằng `futon update`, hoặc `/update` trong app để kiểm tra bản mới.

<details>
<summary><b>Build từ source, binary, gỡ cài đặt</b></summary>

```bash
go install github.com/KabosuNeko/Futon/cmd/futon@latest    # Go 1.26 trở lên
```

Binary có sẵn ở [Releases](https://github.com/KabosuNeko/Futon/releases).

```bash
curl -sSL https://raw.githubusercontent.com/KabosuNeko/Futon/main/install.sh | bash -s -- uninstall
```

</details>

## Terminal

Cần terminal vẽ được ảnh bằng Kitty Graphics Protocol hoặc Sixel:

| Protocol | Terminal |
|---|---|
| **Kitty** (nhanh hơn, tự chọn) | [Kitty](https://sw.kovidgoyal.net/kitty/), [Ghostty](https://ghostty.org/), [WezTerm](https://wezfurlong.org/wezterm/), [kwi](https://apps.kde.org/kwi/), [Warp](https://www.warp.dev/) |
| **Sixel** | [foot](https://codeberg.org/dnkl/foot), [iTerm2](https://iterm2.com/), [Konsole](https://konsole.kde.org/) (từ 22.04), [Rio](https://rioterm.com/), [Contour](https://contour-terminal.org/), [mintty](https://mintty.github.io/), [mlterm](https://github.com/arakiken/mlterm) |
| **Sixel, cần bật** | [Windows Terminal](https://github.com/microsoft/terminal) từ 1.22 (chạy Futon trong WSL), [VS Code](https://code.visualstudio.com/) (`terminal.integrated.enableImages`), [XTerm](https://invisible-island.net/xterm/) (build với `--enable-sixel`) |
| **Không hiện ảnh** | Alacritty, GNOME Terminal và các terminal dựa trên VTE (Ptyxis, Tilix...), st bản gốc (cần patch sixel) |

Ép protocol bằng `FUTON_RENDERER=kitty` hoặc `FUTON_RENDERER=sixel`. Futon tự hỏi terminal hỗ trợ gì khi mở, và báo nếu không hiện được ảnh.

Trong tmux trên Kitty hoặc Ghostty, thêm dòng này vào `~/.tmux.conf`:

```
set -g allow-passthrough on
```

Trên terminal Sixel, tmux phải build với `--enable-sixel`. zellij chỉ hiện ảnh trên terminal Sixel.

## Phím

| Tìm kiếm | | Danh sách chap | |
|---|---|---|---|
| <kbd>Enter</kbd> | Tìm / mở truyện | <kbd>Enter</kbd> | Mở chap |
| <kbd>↑</kbd> <kbd>↓</kbd> | Chọn (cuối feed, bộ lọc: tải trang tiếp) | <kbd>↑</kbd> <kbd>↓</kbd> | Chọn chap |
| <kbd>Tab</kbd> / <kbd>Shift</kbd> <kbd>Tab</kbd> | Tab sau / trước: feed, yêu thích, lịch sử, nguồn, bộ lọc | <kbd>g</kbd> <kbd>Home</kbd> / <kbd>G</kbd> <kbd>End</kbd> | Chap đầu / cuối |
| `/fav` `/his` | Yêu thích / lịch sử (gõ chữ để lọc) | số + <kbd>Enter</kbd> | Nhảy tới chap |
| `/src` | Bật tắt nguồn (<kbd>Space</kbd>, gõ chữ để lọc) | <kbd>Ctrl</kbd> <kbd>F</kbd> | Thêm vào yêu thích |
| `/feed` | Truyện mới cập nhật | <kbd>Ctrl</kbd> <kbd>E</kbd> | Xuất chap đang chọn ra CBZ |
| `/filter` `/f` | Bộ lọc | <kbd>Ctrl</kbd> <kbd>A</kbd> | Xuất cả bộ ra CBZ |
| `/lang vi\|en` | Ngôn ngữ chap MangaDex (được lưu) | <kbd>Esc</kbd> | Hủy xuất cả bộ, hoặc quay lại |
| `/update` | Kiểm tra bản mới | | |
| <kbd>Esc</kbd> | Từ yêu thích, lịch sử, nguồn: quay lại | | |
| <kbd>Ctrl</kbd> <kbd>D</kbd> | Xóa khỏi yêu thích / lịch sử | | |
| <kbd>Ctrl</kbd> <kbd>C</kbd> | Thoát (ở mọi màn hình) | | |

| Đọc truyện | | | |
|---|---|---|---|
| <kbd>→</kbd> <kbd>l</kbd> / <kbd>←</kbd> <kbd>h</kbd> | Trang sau / trước | <kbd>w</kbd> | Webtoon: vừa chiều ngang, cuộn bằng <kbd>↑</kbd> <kbd>↓</kbd> <kbd>Space</kbd> hoặc chuột (được nhớ) |
| <kbd>Shift</kbd> <kbd>↓</kbd> <kbd>j</kbd> / <kbd>Shift</kbd> <kbd>↑</kbd> <kbd>k</kbd> | Chap sau / trước | <kbd>Ctrl</kbd> <kbd>H</kbd> | Ẩn hiện gợi ý phím (được nhớ) |
| <kbd>Ctrl</kbd> <kbd>D</kbd> | Lưu trang đang xem (ảnh gốc) | <kbd>r</kbd> | Tải lại khi lỗi |
| <kbd>Ctrl</kbd> <kbd>E</kbd> | Xuất chap ra CBZ | số + <kbd>Enter</kbd> | Đến trang |
| | | <kbd>Esc</kbd> | Về danh sách chap |

## Nguồn

| Nguồn | Ghi chú |
|---|---|
| **MangaDex** | API chính thức, có tiếng Anh. Bị một số nhà mạng Việt Nam chặn, xem [bên dưới](#mangadex-bị-chặn) |
| **TruyenQQ** | Tự chuyển sang mirror TruyenGG khi domain chính chết |
| **BaoTangTruyen** | |
| **CuuTruyen** | Ảnh đẹp nhất (khoảng 1024px), có lẫn truyện 18+ |

<details>
<summary><b>MangaDex bị chặn</b></summary>

Lỗi kiểu `connection refused` hoặc `connection reset by peer` với `api.mangadex.org` là nhà mạng đang chặn. Nhiều nhà mạng chặn cả DNS lẫn kết nối, nên chỉ đổi DNS là không đủ:

- **VPN cho cả máy**, ví dụ [Cloudflare WARP](https://one.one.one.one/) (miễn phí, có `warp-cli` cho Linux).
- **Proxy chỉ cho Futon** (`http://` hoặc `socks5://`):

  ```bash
  HTTPS_PROXY=socks5://127.0.0.1:1080 futon
  ```

- **Hoặc tắt MangaDex** trong `/src` và dùng các nguồn còn lại.

Kiểm tra: `resolvectl query api.mangadex.org` ra `::1` hoặc `0.0.0.0` là bị chặn DNS. Ra IP thật mà vẫn `connection reset by peer` là bị chặn kết nối, khi đó chỉ VPN hoặc proxy mới giúp được.

</details>

## Dữ liệu

| Gì | Ở đâu |
|---|---|
| Yêu thích, nguồn, `/lang` | `~/.config/futon/userdata.json` |
| Lịch sử đọc | `~/.config/futon/history.json` |
| Ảnh đã lưu, CBZ | `~/Downloads/Futon/` (<kbd>Ctrl</kbd> <kbd>A</kbd> gom vào thư mục riêng của truyện) |

`~/.config` theo `XDG_CONFIG_HOME` nếu có đặt (dữ liệu cũ ở `~/.config/futon` vẫn được dùng tiếp). `~/Downloads` theo thư mục tải về của desktop (`XDG_DOWNLOAD_DIR`, ví dụ `~/Tải xuống`).

## Phát triển

Đọc [AGENTS.md](AGENTS.md) trước: cấu trúc project, quy ước, cách chạy test. Yêu cầu sản phẩm nằm trong [SPEC.md](SPEC.md).

## License

[MIT](LICENSE)
