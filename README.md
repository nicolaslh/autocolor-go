# autocolor-go

一个面向打印和批处理的确定性一键调色 Go 库。它不依赖 AI，也不套用风格滤镜；相同输入和配置始终得到相同结果。

处理链路：

```text
sRGB 解码 → 线性 RGB → 灰度世界白平衡 → 百分位曝光
          → S 曲线 → LAB 饱和度 → CLAHE（可选）
          → Unsharp Mask → sRGB JPEG/PNG/TIFF → ICC/CMYK（可选）
```

## 特性

- 纯 Go 核心算法，支持 JPEG、PNG、TIFF
- 16-bit 输入、线性浮点处理和真实 16-bit TIFF 输出；保留高位深 PNG/TIFF 渐变精度
- 默认忽略最暗/最亮各 5% 像素，以中性色权重计算白平衡，并在低置信度纯色场景自动跳过
- 1%/99% 亮度百分位拉伸，带最小动态范围及打印黑白余量保护
- 在线性 RGB 中计算曝光，在感知亮度上应用 S 曲线，在 CIELAB 中调整饱和度
- 亮度和 LAB 色度均采用保持亮度/色相的色域压缩，减少逐通道截断造成的偏色
- 可选、限幅的 CLAHE 局部对比度增强
- 上下文取消、原子文件写入、透明度保留和处理报告
- 独立 LittleCMS 适配层，可将显式源 ICC 归一化为 sRGB，并用打印机 ICC 输出 16-bit CMYK TIFF

## 安装

```bash
go get github.com/nicolaslh/autocolor-go
```

要求 Go 1.23 或更高版本。只有 ICC/CMYK 转换需要系统安装 LittleCMS 的 `tificc`；普通 RGB 处理没有外部运行时依赖。

## 一键调用

```go
package main

import (
    "context"
    "log"

    autocolor "github.com/nicolaslh/autocolor-go"
)

func main() {
    p, err := autocolor.New(autocolor.DefaultConfig())
    if err != nil {
        log.Fatal(err)
    }

    report, err := p.ProcessFile(
        context.Background(),
        "input.jpg",
        "output.tif",
        autocolor.DefaultEncodeOptions(autocolor.FormatTIFF),
    )
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("WB R/G/B: %.3f/%.3f/%.3f", report.RedGain, report.GreenGain, report.BlueGain)
}
```

已有 `image.Image` 时可直接调用：

```go
result, err := autocolor.AutoColor(context.Background(), source)
```

需要保留 16-bit 返回值时：

```go
result, err := autocolor.AutoColor16(context.Background(), source)
```

批量处理可限制并发数，返回结果仍与任务输入顺序一致：

```go
results := p.ProcessBatch(ctx, []autocolor.FileJob{
    {InputPath: "a.jpg", OutputPath: "a.tif", Options: autocolor.DefaultEncodeOptions(autocolor.FormatTIFF)},
    {InputPath: "b.jpg", OutputPath: "b.tif", Options: autocolor.DefaultEncodeOptions(autocolor.FormatTIFF)},
}, 2) // 大图建议从 1 个 worker 开始，根据内存预算提高
```

要自定义参数，从 `DefaultConfig()` 开始修改：

```go
cfg := autocolor.DefaultConfig()
cfg.CLAHE.Enabled = true
cfg.Saturation.Gain = 1.05
cfg.Sharpen.Amount = 0.5
p, err := autocolor.New(cfg)
```

## 命令行

```bash
go install github.com/nicolaslh/autocolor-go/cmd/autocolor@latest

autocolor -input input.jpg -output output.tif
autocolor -input input.jpg -output output.tif -clahe
autocolor -input input.png -output output.png -depth 16
```

输出扩展名决定格式，可使用 `.jpg`、`.png`、`.tif` 或 `.tiff`。TIFF 默认 16-bit，JPEG/PNG 默认 8-bit；PNG 可用 `-depth 16` 显式输出 16-bit。

### 输入 ICC 归一化

核心算法要求输入为 sRGB。Adobe RGB、Display P3 或相机 RGB 图像应显式提供源 ICC，由 LittleCMS 先转换到 16-bit sRGB TIFF：

```bash
autocolor \
  -input adobe-rgb.jpg \
  -input-icc /path/to/AdobeRGB.icc \
  -output corrected.tif
```

其他 Go 项目可直接调用：

```go
import "github.com/nicolaslh/autocolor-go/icc"

err := icc.NormalizeFileToSRGB(ctx, "input.png", "srgb.tif", "/path/to/input.icc")
```

未传 `-input-icc` 时按 sRGB 解释输入。标准 Go 解码器不会自动应用图片内嵌 ICC，因此不能仅凭“文件带 profile”假设已经完成转换。

### 打印 ICC / CMYK

安装 LittleCMS 工具后，传入打印机或印厂提供的输出 ICC：

```bash
autocolor \
  -input input.jpg \
  -output print-cmyk.tif \
  -icc /path/to/printer.icc
```

该模式采用感知渲染意图、黑点补偿，嵌入目标 ICC，并输出 16-bit CMYK TIFF。ICC 必须与实际打印机、纸张和油墨组合匹配；通用 CMYK 配置不能保证打样一致。

也可在 Go 中单独调用适配层：

```go
import "github.com/nicolaslh/autocolor-go/icc"

converter := icc.DefaultConverter("/path/to/printer.icc")
err := converter.Convert(ctx, "corrected-rgb.tif", "print-cmyk.tif")
```

## 打印说明

- 处理过程不缩放图片。300 DPI 所需像素尺寸为“成品英寸 × 300”，例如 6×4 英寸至少需要 1800×1200 像素。
- 当前编码器不写入物理 DPI/EXIF 元数据；请在排版或打印软件中设置成品尺寸和 300 DPI，并在需要时从原图复制元数据。
- 默认关闭 CLAHE，因为商品图、证件照和肤色通常更适合克制的全局调整。细节不足时再显式开启。
- 核心像素和锐化缓冲使用 `float32` 线性 RGB；默认 TIFF 路径从高位深输入一直保留到 16-bit RGB/CMYK 输出。

## 设计边界

这是“稳定校正”而非“创意调色”。白平衡默认限制增益在 0.67–1.50，并对中性色不足的纯色画面跳过校正；舞台灯、夕阳等有意色偏场景仍建议关闭自动白平衡或使用已知白点/色卡流程。

## 开源协议

[MIT](LICENSE)
