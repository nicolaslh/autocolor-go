# autocolor-go

一个面向打印和批处理的确定性一键调色 Go 库。它不依赖 AI，也不套用风格滤镜；相同输入和配置始终得到相同结果。

处理链路：

```text
内嵌 ICC → sRGB → 线性 RGB → 灰度世界白平衡 → 百分位曝光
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
- 大图的独立逐像素阶段按 `GOMAXPROCS` 静态分行并行，结果与单线程逐字节一致；小图自动串行
- 上下文取消、原子文件写入、内存图像透明度保留和处理报告
- 自动提取 JPEG、PNG 和经典 TIFF 的内嵌 ICC；也可用显式源 ICC 覆盖，并通过 LittleCMS 归一化为 sRGB
- 默认输出无 Alpha、300 DPI 的 8/16-bit RGB TIFF，透明区域在线性光域铺白；线性缓冲按行直接编码，不构造整幅输出中间图；可显式保留 Alpha
- 独立 LittleCMS 适配层，可用打印机 ICC 输出 16-bit CMYK TIFF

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
}, 2) // 单张大图已并行；批处理建议从 1 个 worker 开始，再按 CPU/内存预算提高
```

需要限制单张图片的 CPU 并行度时，可通过 `runtime.GOMAXPROCS` 或环境变量 `GOMAXPROCS` 控制。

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

核心算法要求输入为 sRGB。命令行会自动读取 JPEG APP2、PNG `iCCP` 或经典 TIFF tag 34675 中的内嵌 ICC，并由 LittleCMS 先转换到 16-bit sRGB TIFF。没有内嵌 profile 时按 sRGB 解释输入。

需要覆盖错误或不可信的内嵌 profile 时，显式传入 `-input-icc`；该参数始终优先：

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

// 或自动使用文件内嵌 profile
err = icc.NormalizeEmbeddedToSRGB(ctx, "input.png", "srgb.tif")
```

自动或显式 ICC 归一化都需要系统可执行文件 `tificc`。profile 损坏或转换失败会直接返回错误，不会静默按 sRGB 继续。

### RGB TIFF 输出

TIFF 默认写为 3 通道 RGB、300 DPI；透明像素在线性光域铺到白色背景，以避免普通 sRGB 数值混合造成暗边。Go API 可修改背景、DPI，或显式保留第四个 Alpha 通道：

```go
options := autocolor.DefaultEncodeOptions(autocolor.FormatTIFF)
options.Background = color.White
options.DPI = 300

// 仅用于确实需要透明 TIFF 的后续流程；该兼容路径使用编码器默认分辨率
options.PreserveAlpha = true
```

`ProcessFile` 的默认 RGB TIFF 路径直接从处理后的线性缓冲按行编码。公共 `Encode` API 和 `PreserveAlpha` 兼容路径保持不变。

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
- RGB TIFF 写入 300 DPI 元数据，但不会重采样图像或复制 EXIF；仍需保证像素尺寸满足成品尺寸，并在需要时单独迁移其他元数据。
- 默认关闭 CLAHE，因为商品图、证件照和肤色通常更适合克制的全局调整。细节不足时再显式开启。
- 核心像素和锐化行缓冲使用 `float32` 线性 RGB；默认 TIFF 路径从高位深输入一直保留到 16-bit RGB/CMYK 输出。

## 性能基准

仓库包含一张来自 Go 官方 `golang.org/x/image` 测试数据的实拍图片，许可信息见 `testdata/README.md`。基准在计时外将它居中裁剪并缩放到 1920x1080，用于覆盖真实纹理、暗部、高光和高饱和颜色；它比纯色合成图更能反映调色与锐化阶段的实际开销。

```bash
go test -run '^$' -bench BenchmarkProcessRealPhoto1080p -benchmem .
go test -run '^$' -bench BenchmarkProcessFileRealPhotoTIFF1080p -benchmem .
```

第一组分别测量 8-bit 和 16-bit 内存处理，第二组测量从 PNG 解码到无压缩/Deflate 16-bit RGB TIFF 原子落盘的完整链路。基准结果受 CPU、`GOMAXPROCS` 和存储设备影响，适合在同一环境中比较提交前后变化。

## 设计边界

这是“稳定校正”而非“创意调色”。白平衡默认限制增益在 0.67–1.50，并对中性色不足的纯色画面跳过校正；舞台灯、夕阳等有意色偏场景仍建议关闭自动白平衡或使用已知白点/色卡流程。

## 开源协议

[MIT](LICENSE)
