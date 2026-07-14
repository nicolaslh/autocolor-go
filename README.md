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
- 默认忽略最暗/最亮各 5% 像素计算白平衡，限制通道增益，降低极端场景失控风险
- 1%/99% 亮度百分位拉伸，带最小动态范围保护
- 在线性 RGB 中计算曝光和对比度，在 CIELAB 中调整饱和度
- 可选、限幅的 CLAHE 局部对比度增强
- 上下文取消、原子文件写入、透明度保留和处理报告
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

批量处理可限制并发数，返回结果仍与任务输入顺序一致：

```go
results := p.ProcessBatch(ctx, []autocolor.FileJob{
    {InputPath: "a.jpg", OutputPath: "a.tif", Options: autocolor.DefaultEncodeOptions(autocolor.FormatTIFF)},
    {InputPath: "b.jpg", OutputPath: "b.tif", Options: autocolor.DefaultEncodeOptions(autocolor.FormatTIFF)},
}, 2)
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
```

输出扩展名决定格式，可使用 `.jpg`、`.png`、`.tif` 或 `.tiff`。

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
- 核心处理使用浮点线性 RGB，但普通 RGB TIFF 由 Go 编码器写为 8-bit；ICC 路径由 LittleCMS 输出 16-bit CMYK。

## 设计边界

这是“稳定校正”而非“创意调色”。灰度世界白平衡在大面积单色画面、舞台灯光和日落等场景可能判断错误，因此默认限制增益在 0.67–1.50。对色彩准确性要求很高时，应允许关闭自动白平衡或使用已知白点/色卡流程。

## 开源协议

[MIT](LICENSE)
