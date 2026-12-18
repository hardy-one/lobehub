//! Image decoding, resizing, thumbnail generation, format conversion, metadata
//! probing and BlurHash encoding for PNG, JPEG, WebP and GIF.

use std::io::Cursor;

use ::image::codecs::jpeg::JpegEncoder;
use ::image::codecs::webp::WebPEncoder;
use ::image::imageops::FilterType;
use ::image::{DynamicImage, ImageFormat as CrateImageFormat, ImageReader};

use crate::error::MediaError;

/// JPEG quality used when this crate encodes JPEG output.
pub const JPEG_QUALITY: u8 = 85;
/// Default BlurHash horizontal components.
pub const DEFAULT_BLURHASH_COMPONENTS_X: u32 = 4;
/// Default BlurHash vertical components.
pub const DEFAULT_BLURHASH_COMPONENTS_Y: u32 = 3;

const RESIZE_FILTER: FilterType = FilterType::Lanczos3;

/// Image container formats supported for decoding and encoding.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum ImageFormat {
    /// PNG.
    Png,
    /// JPEG (the 85-quality encoder is used for output).
    Jpeg,
    /// WebP (lossless output).
    WebP,
    /// GIF (first frame on decode; single-frame encode).
    Gif,
}

impl ImageFormat {
    /// MIME type of the format.
    pub const fn mime_type(self) -> &'static str {
        match self {
            Self::Png => "image/png",
            Self::Jpeg => "image/jpeg",
            Self::WebP => "image/webp",
            Self::Gif => "image/gif",
        }
    }

    /// File extension without the leading dot.
    pub const fn extension(self) -> &'static str {
        match self {
            Self::Png => "png",
            Self::Jpeg => "jpg",
            Self::WebP => "webp",
            Self::Gif => "gif",
        }
    }

    fn from_crate(format: CrateImageFormat) -> Option<Self> {
        match format {
            CrateImageFormat::Png => Some(Self::Png),
            CrateImageFormat::Jpeg => Some(Self::Jpeg),
            CrateImageFormat::WebP => Some(Self::WebP),
            CrateImageFormat::Gif => Some(Self::Gif),
            _ => None,
        }
    }

    fn to_crate(self) -> CrateImageFormat {
        match self {
            Self::Png => CrateImageFormat::Png,
            Self::Jpeg => CrateImageFormat::Jpeg,
            Self::WebP => CrateImageFormat::WebP,
            Self::Gif => CrateImageFormat::Gif,
        }
    }
}

/// Image header metadata read without keeping the decoded pixels.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ImageMetadata {
    /// Image width in pixels.
    pub width: u32,
    /// Image height in pixels.
    pub height: u32,
    /// Detected container format.
    pub format: ImageFormat,
}

fn detect_format(bytes: &[u8]) -> Result<ImageFormat, MediaError> {
    if bytes.is_empty() {
        return Err(MediaError::InvalidImage("image data is empty".to_owned()));
    }
    let detected = ::image::guess_format(bytes)
        .map_err(|error| MediaError::InvalidImage(error.to_string()))?;
    ImageFormat::from_crate(detected)
        .ok_or_else(|| MediaError::UnsupportedFormat(format!("{detected:?}")))
}

fn decode(bytes: &[u8]) -> Result<(DynamicImage, ImageFormat), MediaError> {
    let format = detect_format(bytes)?;
    let image = ::image::load_from_memory_with_format(bytes, format.to_crate())
        .map_err(|error| MediaError::InvalidImage(error.to_string()))?;
    Ok((image, format))
}

/// Reads dimensions and format from the image header.
pub fn probe_image(bytes: &[u8]) -> Result<ImageMetadata, MediaError> {
    let format = detect_format(bytes)?;
    let reader = ImageReader::with_format(Cursor::new(bytes), format.to_crate());
    let (width, height) = reader
        .into_dimensions()
        .map_err(|error| MediaError::InvalidImage(error.to_string()))?;
    Ok(ImageMetadata {
        width,
        height,
        format,
    })
}

/// Fully decodes image bytes into a [`DynamicImage`].
pub fn decode_image(bytes: &[u8]) -> Result<DynamicImage, MediaError> {
    decode(bytes).map(|(image, _)| image)
}

/// Converts the image to `target`, preserving its pixel dimensions.
///
/// JPEG output drops any alpha channel and is encoded at [`JPEG_QUALITY`].
/// WebP output is lossless.
pub fn convert_format(bytes: &[u8], target: ImageFormat) -> Result<Vec<u8>, MediaError> {
    let (image, _) = decode(bytes)?;
    encode(&image, target)
}

/// Resizes the image to fit inside `max_width` x `max_height`, preserving the
/// aspect ratio and never enlarging it. Output stays in the source format.
pub fn resize(bytes: &[u8], max_width: u32, max_height: u32) -> Result<Vec<u8>, MediaError> {
    if max_width == 0 || max_height == 0 {
        return Err(MediaError::InvalidInput(
            "max dimensions must be greater than zero".to_owned(),
        ));
    }

    let (image, format) = decode(bytes)?;
    let (target_width, target_height) =
        fit_dimensions(image.width(), image.height(), max_width, max_height);
    let resized = if target_width == image.width() && target_height == image.height() {
        image
    } else {
        image.resize_exact(target_width, target_height, RESIZE_FILTER)
    };
    encode(&resized, format)
}

/// Builds a thumbnail whose longest edge is at most `max_edge` pixels,
/// preserving the aspect ratio, never enlarging it, and keeping the source
/// format.
pub fn thumbnail(bytes: &[u8], max_edge: u32) -> Result<Vec<u8>, MediaError> {
    if max_edge == 0 {
        return Err(MediaError::InvalidInput(
            "thumbnail max edge must be greater than zero".to_owned(),
        ));
    }
    resize(bytes, max_edge, max_edge)
}

/// Computes a BlurHash placeholder string for the image.
///
/// `components_x` and `components_y` must be in `1..=9`; the encoder rejects
/// any other value with [`MediaError::BlurHash`].
pub fn blurhash(bytes: &[u8], components_x: u32, components_y: u32) -> Result<String, MediaError> {
    let (image, _) = decode(bytes)?;
    let rgba = image.to_rgba8();
    let (width, height) = rgba.dimensions();
    blurhash::encode(components_x, components_y, width, height, rgba.as_raw())
        .map_err(|error| MediaError::BlurHash(error.to_string()))
}

/// [`blurhash`] with the default 4x3 components.
pub fn blurhash_default(bytes: &[u8]) -> Result<String, MediaError> {
    blurhash(
        bytes,
        DEFAULT_BLURHASH_COMPONENTS_X,
        DEFAULT_BLURHASH_COMPONENTS_Y,
    )
}

fn fit_dimensions(width: u32, height: u32, max_width: u32, max_height: u32) -> (u32, u32) {
    if width == 0 || height == 0 || (width <= max_width && height <= max_height) {
        return (width, height);
    }

    let scale = (max_width as f64 / width as f64).min(max_height as f64 / height as f64);
    let scaled_width = ((width as f64) * scale).round().max(1.0) as u32;
    let scaled_height = ((height as f64) * scale).round().max(1.0) as u32;
    (
        scaled_width.min(max_width).max(1),
        scaled_height.min(max_height).max(1),
    )
}

fn encode(image: &DynamicImage, format: ImageFormat) -> Result<Vec<u8>, MediaError> {
    match format {
        ImageFormat::Png => write_to(image, CrateImageFormat::Png),
        ImageFormat::Jpeg => {
            let mut buffer = Vec::new();
            let encoder = JpegEncoder::new_with_quality(&mut buffer, JPEG_QUALITY);
            image.write_with_encoder(encoder).map_err(encode_error)?;
            Ok(buffer)
        }
        ImageFormat::WebP => {
            let mut buffer = Vec::new();
            let encoder = WebPEncoder::new_lossless(&mut buffer);
            image.write_with_encoder(encoder).map_err(encode_error)?;
            Ok(buffer)
        }
        ImageFormat::Gif => write_to(image, CrateImageFormat::Gif),
    }
}

fn write_to(image: &DynamicImage, format: CrateImageFormat) -> Result<Vec<u8>, MediaError> {
    let mut cursor = Cursor::new(Vec::new());
    image.write_to(&mut cursor, format).map_err(encode_error)?;
    Ok(cursor.into_inner())
}

fn encode_error(error: ::image::ImageError) -> MediaError {
    MediaError::ImageEncode(error.to_string())
}
