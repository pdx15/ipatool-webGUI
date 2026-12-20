# 🖥️ ipatool GUI – Hướng dẫn sử dụng (Tiếng Việt)

🌍 Ngôn ngữ khác: [danh sách hướng dẫn](README.md)

Giao diện đồ họa (GUI) của **ipatool** cho phép tìm kiếm, lấy giấy phép và tải các gói `.ipa` từ Apple App Store mà không cần dòng lệnh, rồi cài đặt chúng lên iPhone, iPad hoặc Apple TV.

---

## 🚀 Khởi động trong một cú nhấp

1. **Giải nén tệp** vào một thư mục bất kỳ.
2. **Nhấp đúp vào `ipatool-gui.bat`** (hoặc `ipatool.exe`).
3. Giao diện mở ra trong trình duyệt.

## 🍎🐧 Chạy trên macOS và Linux

Tệp nén đã chứa mọi thứ chương trình cần: các công cụ Apple, `usbmuxd` và thư viện của chúng. Không cần Homebrew hay gói của bản phân phối.

1. **Tải tệp nén cho hệ thống của bạn:** `…-arm64-macOS.tar.gz`, `…-amd64-macOS.tar.gz`, `…-amd64-linux.tar.gz` (x86_64) hoặc `…-arm64-linux.tar.gz` (ARM: Raspberry Pi, máy chủ ARM, máy ảo ARM).
2. **Giải nén và chạy ngay trong thư mục:** `./ipatool-gui.sh` — chương trình tìm thư mục `tools/` bên cạnh nó.
3. **macOS:** gỡ thuộc tính cách ly một lần: `xattr -dr com.apple.quarantine .`
4. **Linux:** lần chạy đầu tiên hãy bấm **“Bật quyền truy cập USB”** — chương trình hỏi mật khẩu quản trị một lần, cài quy tắc udev và khởi động `usbmuxd` đi kèm. Không có bước này máy tính không thấy iPhone qua cáp: đây là bước duy nhất không thể nằm trong tệp nén vì nó ghi vào `/etc`.

> Bản Linux cần glibc 2.31 trở lên — tức Debian 11, Ubuntu 20.04, RHEL 9, Fedora và các bản mới hơn, kể cả bản ARM.

---

## 1. Tài khoản Apple ID

- Nhập email và mật khẩu; mã xác thực hai lớp gồm sáu chữ số được hỏi trong một hộp thoại riêng.
- Cụm mật khẩu cho kho khóa cục bộ do GUI tự tạo, không cần mở terminal và không phải mật khẩu Apple ID.
- Sau khi đăng nhập, lịch sử mua hàng được tải về và phiên đăng nhập được giữ cho lần mở sau.

## 2. Tìm kiếm ứng dụng

- Ô tìm kiếm nhận tên ứng dụng, Bundle ID hoặc liên kết App Store (`https://apps.apple.com/app/id…`).
- Có bộ lọc cho iPhone, iPad và Apple TV.
- Mỗi dòng hiển thị biểu tượng, giá, phiên bản, Bundle ID và các nút **Tải xuống**, lấy giấy phép, **Phiên bản**.
- Ngoài các ứng dụng hiện có, danh mục kèm sẵn các ứng dụng đã bị gỡ khỏi App Store cũng được hiển thị.

## 3. Tải trực tiếp

- Nhập Bundle ID hoặc App ID dạng số rồi bắt đầu tải.
- Có thể chỉ định ID phiên bản để lấy bản dựng cũ.
- Gói được lưu vào thư mục thư viện hiển thị trong ô; giấy phép được lấy tự động.
- Nếu không đặt tên, tệp được đặt theo tên ứng dụng, phiên bản, iOS tối thiểu và phần trước `@` của Apple ID, ví dụ `Pinterest_14.39_iOS16.0_spdx15.ipa`.

## 4. Tải hàng loạt

- Dán danh sách hoặc chọn tệp `.txt`: mỗi dòng gồm tên và App ID dạng số (`1Password 7: 568903335`); liên kết App Store cũng được hiểu.
- Chọn nền tảng và việc tự lấy giấy phép, rồi nhấn **Kiểm tra với Apple ID**: mỗi ID đi qua đường tải trực tiếp nên kết quả cho biết thực sự tải được gì.
- Ứng dụng mà tài khoản không sở hữu được liệt kê riêng là bị lọc ra; phần còn lại có thể chọn và tải bằng **Tải các mục đã chọn**, qua cùng một hàng đợi.
- Ứng dụng không phản hồi lâu hơn giới hạn đã đặt bị đánh dấu «treo» và có thể thử lại; danh sách lưu được thành tệp `.txt`.

## 5. Lịch sử phiên bản

- Nhập Bundle ID hoặc App ID rồi lấy danh sách phiên bản.
- Danh sách hiển thị mọi bản dựng đã phát hành kèm ngày phát hành.
- Mỗi dòng tải được riêng lẻ, qua cùng hàng đợi tải xuống.

## 6. Lịch sử mua hàng

- Mọi ứng dụng của Apple ID đang dùng, kèm Bundle ID, App ID và ngày mua; danh sách được tải sau khi đăng nhập và làm mới bằng **Làm mới**.
- Lọc theo hệ điều hành và tùy chọn **Chỉ ứng dụng ẩn** kèm số lượng: ứng dụng bị ẩn khỏi cửa hàng thường chỉ tìm thấy ở đây.
- Mỗi dòng có **Tải xuống** và **Phiên bản**.
- Danh sách lưu được thành `.txt` và dùng ngay làm đầu vào cho tải hàng loạt.

## 7. Trình quản lý tải xuống

- Hiển thị phần trăm, tốc độ và trạng thái theo thời gian thực.
- Một nút mở thư mục chứa tệp `.ipa` đã tải xong.

## 8. Hàng đợi tải xuống có tạm dừng và tiếp tục

- Mọi lượt tải — một ứng dụng, một phiên bản cũ hay một mục trong lần tải hàng loạt — đều vào một hàng đợi chung và hiển thị vị trí của mình.
- Với từng tệp: **Tạm dừng**, **Tiếp tục**, **Hủy** và ↑/↓ để đổi thứ tự các mục đang chờ, cùng **Tạm dừng tất cả** và **Tiếp tục tất cả**.
- Tạm dừng không làm mất phần đã tải: ipatool ghi vào `<tên>.ipa.tmp` và tiếp tục bằng yêu cầu theo dải từ byte cuối cùng.
- Mặc định chỉ tải một tệp mỗi lần vì Apple giới hạn các phiên truyền song song.

## 9. Thư viện .IPA

- Tab riêng liệt kê mọi tệp `.ipa` và `.pkg` trong thư mục tải xuống: tên, phiên bản, hệ điều hành tối thiểu, dung lượng và ngày — đọc từ chính gói.
- **Tài khoản** của gói lấy từ `iTunesMetadata.plist` bên trong `.ipa`, nên vẫn đúng sau khi đổi tên tệp; hiển thị bằng nhãn 👤.
- Sắp xếp theo tên, ngày, dung lượng hoặc phiên bản; đổi chiều bằng ↑/↓.
- Lọc theo **tài khoản** và theo **hệ điều hành** (iOS/iPadOS, tvOS, macOS, khác); cả hai chỉ ẩn bớt dòng.
- Chọn nhiều gói và bấm **Cài đặt mục đã chọn**, hoặc **Cài đặt tất cả** cho toàn bộ thư viện.
- Cài đặt bằng một cú nhấp, không phải tải tệp lên trình duyệt lần nữa; xóa có xác nhận. `.pkg` (ứng dụng macOS) có trong danh sách nhưng không cài được lên iPhone/iPad.

## 10. Cài đặt lên thiết bị

- iPhone/iPad đang kết nối được nhận diện tự động bằng `libimobiledevice`, việc cài đặt do `ideviceinstaller` thực hiện.
- **Hàng đợi cài đặt:** mỗi thiết bị cài một gói một lần, nhiều thiết bị chạy song song. Mục đang chờ hiển thị vị trí và có thể hủy.
- **Không dây:** thiết bị cùng mạng Wi-Fi hiện cạnh thiết bị USB và được cài bằng `ideviceinstaller -n`. Danh sách tự làm mới mỗi năm giây.
- **Ghép nối tự bắt đầu.** Cắm cáp và mở khóa màn hình: iPhone tự hỏi *Tin cậy máy tính này?*. Hãy nhấn Tin cậy; nút **Ghép nối** chỉ là phương án dự phòng khi câu hỏi không xuất hiện.
- **Vì sao không thấy thiết bị qua Wi-Fi?** Tab này nói lý do, còn nút chẩn đoán cho biết đã tìm thấy công cụ nào, chúng có hỗ trợ `-n` không, dịch vụ Bonjour có chạy không và `idevice_id -n` trả lời gì. Trên Windows còn có `netmuxd` chạy kèm: nó tự tìm thiết bị và chuyển phần còn lại cho dịch vụ của Apple, nên iTunes vẫn hoạt động như cũ.
- **Khả năng hiện diện phụ thuộc nguồn điện.** Khi đang sạc, điện thoại thường vẫn trả lời dù màn hình khóa; khi chạy pin, nó thường biến mất đúng lúc khóa màn hình, và ở chế độ tiết kiệm pin thì gần như ngay lập tức. Mở khóa hoặc cắm sạc là nó trở lại trong vài giây.
- **Thẻ thiết bị hiện mức pin:** 🔋 với phần trăm và trạng thái đang sạc hay dùng pin; thiết bị chưa từng trả lời thì không có dòng này.
- **Apple TV / tvOS:** TV không có cổng USB nên được ghép nối qua mạng. Trên TV mở Cài đặt → Thiết bị điều khiển từ xa và thiết bị → Ứng dụng điều khiển từ xa và thiết bị và để màn hình đó mở — trên đó sẽ hiện mã.

  Mỗi hệ thống làm được gì:

  | Hệ thống | Apple TV trong danh sách | Ghép nối | Cài `.ipa` | tvOS 26.4+ |
  | --- | --- | --- | --- | --- |
  | Windows | qua Wi-Fi (`_apple-mobdev2`) | `idevicepair -w`, PIN trong cửa sổ console | `ideviceinstaller -n` | ❌ cần Mac có CoreDevice |
  | macOS cũ không có Xcode | qua Wi-Fi (`_apple-mobdev2`) | `idevicepair -w`, PIN trong ô của GUI | `ideviceinstaller -n` | ❌ cần Mac có CoreDevice |
  | macOS cũ có Xcode 15+ | CoreDevice (`xcrun devicectl`) | `devicectl manage pair` theo identifier, PIN trong GUI | `devicectl device install app` | ✅ |
  | macOS mới (26/27) | CoreDevice (`/usr/bin/devicectl`), không cần Xcode | `devicectl manage pair` theo identifier, PIN trong GUI | `devicectl device install app` | ✅ |

  - **macOS có CoreDevice** — trên macOS 26/27 CoreDevice nằm trong hệ thống, không cần Xcode; trên macOS cũ hơn nó đi kèm Xcode 15+. TV tự xuất hiện trong danh sách với nhãn «Xcode». Bấm **Ghép nối** và nhập mã trên màn hình TV: ứng dụng tự tìm TV trong mạng và sau khi nhập mã sẽ kiểm tra xem TV có thật sự trả lời không, nên không có «Đã ghép nối» giả.
  - **macOS cũ không có Xcode và Windows:** dùng cách cổ điển — **Ghép nối** chạy `idevicepair -w`, PIN nhập vào ô (trên Windows là cửa sổ console vừa mở; lệnh sẵn sàng cho thư mục `tools` được hiện bên cạnh). Cách này dùng được với TV tới **tvOS 26.4**: từ 26.4 Apple đã bỏ cả cách ghép nối cổ điển lẫn giao thức cài đặt cũ — TV chỉ tự quảng bá qua RemotePairing, và chỉ CoreDevice hiểu được nó. TV chạy tvOS 26.4 trở lên không ghép nối được từ Windows hay từ macOS cũ: cần một máy Mac có CoreDevice.
  - **Apple TV không cần netmuxd.** Nó dùng để tìm iPhone trong mạng; TV được ghép nối bằng CoreDevice hoặc bằng cách nhập PIN cổ điển.
  - Sau đó cài đặt giống như trên iPhone: chọn thiết bị và bấm **Cài đặt**.

## 11. Chế độ nhà phát triển

- Mặc định tắt; chưa bật thì không ghi gì và lựa chọn được nhớ cho lần sau.
- Liệt kê mọi trao đổi giữa trình duyệt và máy chủ: phương thức, đường dẫn, mã HTTP, thời gian và dung lượng; nhấp vào dòng để xem nội dung.
- Lọc theo văn bản, ẩn các lời gọi thành công, tạm dừng ghi và lưu toàn bộ nhật ký hoặc mục đang chọn ra tệp văn bản.
- Nhật ký chỉ nằm trong bộ nhớ của tab (200 lời gọi gần nhất) và không được gửi đi đâu.

## 12. Ngôn ngữ và giao diện

- Nút trên thanh tiêu đề đổi giữa tiếng Việt, tiếng Anh, tiếng Nga, tiếng Đức, tiếng Tây Ban Nha, tiếng Nhật, tiếng Hindi và tiếng Trung; trước lần chọn đầu tiên, giao diện theo ngôn ngữ trình duyệt.
- Nút mặt trời/mặt trăng bên cạnh đổi giữa giao diện tối và sáng, lựa chọn được ghi nhớ.

---

Bản chi tiết nhất, kèm xử lý sự cố trên Windows: [English](GUIDE.en.md) · [Русский](GUIDE.ru.md)
