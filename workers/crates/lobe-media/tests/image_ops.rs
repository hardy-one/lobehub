use std::io::Cursor;

use image::{DynamicImage, ImageFormat as CrateImageFormat, Rgb, RgbImage, Rgba, RgbaImage};
use lobe_media::image::{
    blurhash, blurhash_default, convert_format, decode_image, probe_image, resize, thumbnail,
    ImageFormat, ImageMetadata, DEFAULT_BLURHASH_COMPONENTS_X, DEFAULT_BLURHASH_COMPONENTS_Y,
};
use lobe_media::MediaError;

fn gradient_rgba(width: u32, height: u32) -> DynamicImage {
    let mut buffer = RgbaImage::new(width, height);
    for (x, y, pixel) in buffer.enumerate_pixels_mut() {
        let red = (x * 255 / width.max(1)) as u8;
        let green = (y * 255 / height.max(1)) as u8;
        *pixel = Rgba([red, green, 128, 255]);
    }
    DynamicImage::ImageRgba8(buffer)
}

fn gradient_rgb(width: u32, height: u32) -> DynamicImage {
    let mut buffer = RgbImage::new(width, height);
    for (x, y, pixel) in buffer.enumerate_pixels_mut() {
        let red = (x * 255 / width.max(1)) as u8;
        let green = (y * 255 / height.max(1)) as u8;
        *pixel = Rgb([red, green, 64]);
    }
    DynamicImage::ImageRgb8(buffer)
}

fn encode_with_image_crate(image: &DynamicImage, format: CrateImageFormat) -> Vec<u8> {
    let mut cursor = Cursor::new(Vec::new());
    image.write_to(&mut cursor, format).unwrap();
    cursor.into_inner()
}

/// Builds a 64x40 in-memory test image in the requested format.
fn sample(format: ImageFormat) -> Vec<u8> {
    let (image, crate_format) = match format {
        ImageFormat::Png => (gradient_rgba(64, 40), CrateImageFormat::Png),
        ImageFormat::Jpeg => (gradient_rgb(64, 40), CrateImageFormat::Jpeg),
        ImageFormat::WebP => (gradient_rgba(64, 40), CrateImageFormat::WebP),
        ImageFormat::Gif => (gradient_rgba(64, 40), CrateImageFormat::Gif),
    };
    encode_with_image_crate(&image, crate_format)
}

#[test]
fn decodes_and_probes_png_jpeg_webp_gif() {
    for format in [
        ImageFormat::Png,
        ImageFormat::Jpeg,
        ImageFormat::WebP,
        ImageFormat::Gif,
    ] {
        let bytes = sample(format);
        let metadata = probe_image(&bytes).unwrap();
        assert_eq!(
            metadata,
            ImageMetadata {
                width: 64,
                height: 40,
                format,
            },
            "metadata for {format:?}"
        );

        let decoded = decode_image(&bytes).unwrap();
        assert_eq!((decoded.width(), decoded.height()), (64, 40), "{format:?}");
    }

    assert_eq!(ImageFormat::Png.mime_type(), "image/png");
    assert_eq!(ImageFormat::Png.extension(), "png");
    assert_eq!(ImageFormat::Jpeg.mime_type(), "image/jpeg");
    assert_eq!(ImageFormat::Jpeg.extension(), "jpg");
    assert_eq!(ImageFormat::WebP.mime_type(), "image/webp");
    assert_eq!(ImageFormat::WebP.extension(), "webp");
    assert_eq!(ImageFormat::Gif.mime_type(), "image/gif");
    assert_eq!(ImageFormat::Gif.extension(), "gif");
}

#[test]
fn rejects_invalid_and_unsupported_inputs() {
    assert!(matches!(probe_image(&[]), Err(MediaError::InvalidImage(_))));
    assert!(matches!(
        probe_image(b"not an image at all"),
        Err(MediaError::InvalidImage(_))
    ));
    // BMP magic bytes are recognized but BMP is not a supported container.
    assert!(matches!(
        probe_image(b"BM this is not a supported bmp"),
        Err(MediaError::UnsupportedFormat(_))
    ));

    let png = sample(ImageFormat::Png);
    assert!(matches!(
        resize(&png, 0, 10),
        Err(MediaError::InvalidInput(_))
    ));
    assert!(matches!(
        resize(&png, 10, 0),
        Err(MediaError::InvalidInput(_))
    ));
    assert!(matches!(
        thumbnail(&png, 0),
        Err(MediaError::InvalidInput(_))
    ));
}

#[test]
fn resize_preserves_aspect_ratio_and_never_enlarges() {
    let png = sample(ImageFormat::Png);

    let resized = resize(&png, 32, 32).unwrap();
    let metadata = probe_image(&resized).unwrap();
    assert_eq!((metadata.width, metadata.height), (32, 20));
    assert_eq!(metadata.format, ImageFormat::Png);
    assert_eq!(decode_image(&resized).unwrap().width(), 32);

    let not_enlarged = resize(&png, 128, 128).unwrap();
    let metadata = probe_image(&not_enlarged).unwrap();
    assert_eq!((metadata.width, metadata.height), (64, 40));

    let height_bound = resize(&png, 100, 16).unwrap();
    let metadata = probe_image(&height_bound).unwrap();
    assert_eq!((metadata.width, metadata.height), (26, 16));

    let jpeg = sample(ImageFormat::Jpeg);
    let resized_jpeg = resize(&jpeg, 32, 32).unwrap();
    let metadata = probe_image(&resized_jpeg).unwrap();
    assert_eq!((metadata.width, metadata.height), (32, 20));
    assert_eq!(metadata.format, ImageFormat::Jpeg);
}

#[test]
fn thumbnail_fits_within_max_edge() {
    let png = sample(ImageFormat::Png);
    let thumb = thumbnail(&png, 24).unwrap();
    let metadata = probe_image(&thumb).unwrap();
    assert_eq!((metadata.width, metadata.height), (24, 15));
    assert_eq!(metadata.format, ImageFormat::Png);

    let thumb_large = thumbnail(&png, 256).unwrap();
    let metadata = probe_image(&thumb_large).unwrap();
    assert_eq!((metadata.width, metadata.height), (64, 40));
}

#[test]
fn convert_format_preserves_dimensions_and_target_format() {
    let png = sample(ImageFormat::Png);
    for target in [
        ImageFormat::Png,
        ImageFormat::Jpeg,
        ImageFormat::WebP,
        ImageFormat::Gif,
    ] {
        let converted = convert_format(&png, target).unwrap();
        let metadata = probe_image(&converted).unwrap();
        assert_eq!(metadata.width, 64, "{target:?}");
        assert_eq!(metadata.height, 40, "{target:?}");
        assert_eq!(metadata.format, target, "{target:?}");
        assert!(!converted.is_empty(), "{target:?}");
    }

    let jpeg = sample(ImageFormat::Jpeg);
    let from_jpeg = convert_format(&jpeg, ImageFormat::Png).unwrap();
    assert_eq!(probe_image(&from_jpeg).unwrap().format, ImageFormat::Png);
    assert_eq!(
        (
            probe_image(&from_jpeg).unwrap().width,
            probe_image(&from_jpeg).unwrap().height
        ),
        (64, 40)
    );
}

#[test]
fn blurhash_strings_are_valid_and_deterministic() {
    let png = sample(ImageFormat::Png);

    let hash = blurhash_default(&png).unwrap();
    assert_eq!(hash, blurhash(&png, 4, 3).unwrap());
    assert_eq!(DEFAULT_BLURHASH_COMPONENTS_X, 4);
    assert_eq!(DEFAULT_BLURHASH_COMPONENTS_Y, 3);
    // 4x3 components: 1 size flag + 1 max AC + 4 DC + 11 AC * 2 = 28 chars.
    assert_eq!(hash.len(), 28);
    const BASE83: &str =
        "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz#$%*+,-.:;=?@[]^_{|}~";
    assert!(
        hash.chars().all(|character| BASE83.contains(character)),
        "hash `{hash}` must only use BlurHash base83 characters"
    );
    let decoded: Result<Vec<u8>, _> = blurhash::decode(&hash, 8, 4, 1.0);
    assert!(decoded.is_ok(), "hash `{hash}` should decode: {decoded:?}");
    assert_eq!(decoded.unwrap().len(), 8 * 4 * 4);

    // Deterministic across repeated calls.
    assert_eq!(hash, blurhash_default(&png).unwrap());

    // A different component count yields a different, shorter hash.
    let small = blurhash(&png, 2, 2).unwrap();
    assert_eq!(small.len(), 12);
    assert_ne!(small, hash);

    // Every decode format produces a valid blurhash.
    for format in [
        ImageFormat::Png,
        ImageFormat::Jpeg,
        ImageFormat::WebP,
        ImageFormat::Gif,
    ] {
        let bytes = sample(format);
        let hash = blurhash_default(&bytes).unwrap();
        assert_eq!(hash.len(), 28, "{format:?}");
        assert!(blurhash::decode(&hash, 4, 4, 1.0).is_ok(), "{format:?}");
    }

    // Out-of-range components are rejected.
    assert!(matches!(blurhash(&png, 0, 3), Err(MediaError::BlurHash(_))));
    assert!(matches!(
        blurhash(&png, 4, 10),
        Err(MediaError::BlurHash(_))
    ));
}
