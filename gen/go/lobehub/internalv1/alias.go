// Package internalv1 re-exports the generated WorkerService protobuf and gRPC
// types under a Go path that is importable outside gen/go/lobehub.
//
// The proto package is lobehub.internal.v1 (proto/lobehub/internal/v1/worker.proto),
// so protoc-gen-go with paths=source_relative writes the generated package to
// gen/go/lobehub/internal/v1. Go treats the directory element "internal" as
// import-restricted: only packages under gen/go/lobehub may import it, which
// blocks internal/platform/workerclient and every other backend package.
//
// Every exported symbol is re-declared here as a type alias, constant, or
// forwarding function. Type aliases are identical types, not wrappers, so
// values, oneofs, method sets, reflection descriptors, and gRPC registration
// are unchanged. Callers import this package instead of the restricted path.
package internalv1

import (
	"google.golang.org/grpc"

	pb "github.com/hardy-one/lobehub-native/gen/go/lobehub/internal/v1"
)

// Enums and their values.
type (
	DocumentFormat  = pb.DocumentFormat
	TokenEncoding   = pb.TokenEncoding
	TokenAccuracy   = pb.TokenAccuracy
	ImageFormat     = pb.ImageFormat
	ContainerFormat = pb.ContainerFormat
)

const (
	DocumentFormat_DOCUMENT_FORMAT_UNSPECIFIED = pb.DocumentFormat_DOCUMENT_FORMAT_UNSPECIFIED
	DocumentFormat_DOCUMENT_FORMAT_PDF         = pb.DocumentFormat_DOCUMENT_FORMAT_PDF
	DocumentFormat_DOCUMENT_FORMAT_DOCX        = pb.DocumentFormat_DOCUMENT_FORMAT_DOCX
	DocumentFormat_DOCUMENT_FORMAT_XLSX        = pb.DocumentFormat_DOCUMENT_FORMAT_XLSX
	DocumentFormat_DOCUMENT_FORMAT_PPTX        = pb.DocumentFormat_DOCUMENT_FORMAT_PPTX
	DocumentFormat_DOCUMENT_FORMAT_EPUB        = pb.DocumentFormat_DOCUMENT_FORMAT_EPUB
	DocumentFormat_DOCUMENT_FORMAT_HTML        = pb.DocumentFormat_DOCUMENT_FORMAT_HTML
	DocumentFormat_DOCUMENT_FORMAT_MARKDOWN    = pb.DocumentFormat_DOCUMENT_FORMAT_MARKDOWN
	DocumentFormat_DOCUMENT_FORMAT_TEXT        = pb.DocumentFormat_DOCUMENT_FORMAT_TEXT

	TokenEncoding_TOKEN_ENCODING_UNSPECIFIED = pb.TokenEncoding_TOKEN_ENCODING_UNSPECIFIED
	TokenEncoding_TOKEN_ENCODING_O200K_BASE  = pb.TokenEncoding_TOKEN_ENCODING_O200K_BASE
	TokenEncoding_TOKEN_ENCODING_CL100K_BASE = pb.TokenEncoding_TOKEN_ENCODING_CL100K_BASE

	TokenAccuracy_TOKEN_ACCURACY_UNSPECIFIED = pb.TokenAccuracy_TOKEN_ACCURACY_UNSPECIFIED
	TokenAccuracy_TOKEN_ACCURACY_EXACT       = pb.TokenAccuracy_TOKEN_ACCURACY_EXACT
	TokenAccuracy_TOKEN_ACCURACY_ESTIMATED   = pb.TokenAccuracy_TOKEN_ACCURACY_ESTIMATED

	ImageFormat_IMAGE_FORMAT_UNSPECIFIED = pb.ImageFormat_IMAGE_FORMAT_UNSPECIFIED
	ImageFormat_IMAGE_FORMAT_PNG         = pb.ImageFormat_IMAGE_FORMAT_PNG
	ImageFormat_IMAGE_FORMAT_JPEG        = pb.ImageFormat_IMAGE_FORMAT_JPEG
	ImageFormat_IMAGE_FORMAT_WEBP        = pb.ImageFormat_IMAGE_FORMAT_WEBP
	ImageFormat_IMAGE_FORMAT_GIF         = pb.ImageFormat_IMAGE_FORMAT_GIF

	ContainerFormat_CONTAINER_FORMAT_UNSPECIFIED = pb.ContainerFormat_CONTAINER_FORMAT_UNSPECIFIED
	ContainerFormat_CONTAINER_FORMAT_WEBM        = pb.ContainerFormat_CONTAINER_FORMAT_WEBM
	ContainerFormat_CONTAINER_FORMAT_MP4         = pb.ContainerFormat_CONTAINER_FORMAT_MP4
	ContainerFormat_CONTAINER_FORMAT_MP3         = pb.ContainerFormat_CONTAINER_FORMAT_MP3
	ContainerFormat_CONTAINER_FORMAT_WAV         = pb.ContainerFormat_CONTAINER_FORMAT_WAV
)

var (
	DocumentFormat_name   = pb.DocumentFormat_name
	DocumentFormat_value  = pb.DocumentFormat_value
	TokenEncoding_name    = pb.TokenEncoding_name
	TokenEncoding_value   = pb.TokenEncoding_value
	TokenAccuracy_name    = pb.TokenAccuracy_name
	TokenAccuracy_value   = pb.TokenAccuracy_value
	ImageFormat_name      = pb.ImageFormat_name
	ImageFormat_value     = pb.ImageFormat_value
	ContainerFormat_name  = pb.ContainerFormat_name
	ContainerFormat_value = pb.ContainerFormat_value

	File_lobehub_internal_v1_worker_proto = pb.File_lobehub_internal_v1_worker_proto
)

// Proto messages, oneof wrappers, and gRPC service types.
type (
	RequestOptions                        = pb.RequestOptions
	ZipLimits                             = pb.ZipLimits
	DocumentParseOptions                  = pb.DocumentParseOptions
	PdfPageLocation                       = pb.PdfPageLocation
	XlsxSheetLocation                     = pb.XlsxSheetLocation
	PptxSlideLocation                     = pb.PptxSlideLocation
	EpubChapterLocation                   = pb.EpubChapterLocation
	DocumentLocation                      = pb.DocumentLocation
	DocumentLocation_PdfPage              = pb.DocumentLocation_PdfPage
	DocumentLocation_XlsxSheet            = pb.DocumentLocation_XlsxSheet
	DocumentLocation_PptxSlide            = pb.DocumentLocation_PptxSlide
	DocumentLocation_EpubChapter          = pb.DocumentLocation_EpubChapter
	DocumentBlock                         = pb.DocumentBlock
	DocumentMetadata                      = pb.DocumentMetadata
	Document                              = pb.Document
	ParseDocumentRequest                  = pb.ParseDocumentRequest
	ParseDocumentResponse                 = pb.ParseDocumentResponse
	ChunkOptions                          = pb.ChunkOptions
	DocumentChunk                         = pb.DocumentChunk
	ChunkMetadata                         = pb.ChunkMetadata
	ChunkDocumentRequest                  = pb.ChunkDocumentRequest
	ChunkDocumentResponse                 = pb.ChunkDocumentResponse
	CountTokensRequest                    = pb.CountTokensRequest
	TokenCount                            = pb.TokenCount
	CountTokensResponse                   = pb.CountTokensResponse
	ProbeImageRequest                     = pb.ProbeImageRequest
	ProbeImageResponse                    = pb.ProbeImageResponse
	ResizeImageRequest                    = pb.ResizeImageRequest
	ResizeImageResponse                   = pb.ResizeImageResponse
	ThumbnailImageRequest                 = pb.ThumbnailImageRequest
	ThumbnailImageResponse                = pb.ThumbnailImageResponse
	ConvertImageRequest                   = pb.ConvertImageRequest
	ConvertImageResponse                  = pb.ConvertImageResponse
	BlurHashImageRequest                  = pb.BlurHashImageRequest
	BlurHashImageResponse                 = pb.BlurHashImageResponse
	ProbeMediaRequest                     = pb.ProbeMediaRequest
	ProbeMediaResponse                    = pb.ProbeMediaResponse
	FrameTimestamps                       = pb.FrameTimestamps
	ExtractFramesRequest                  = pb.ExtractFramesRequest
	ExtractFramesRequest_FrameCount       = pb.ExtractFramesRequest_FrameCount
	ExtractFramesRequest_Timestamps       = pb.ExtractFramesRequest_Timestamps
	MediaFrame                            = pb.MediaFrame
	ExtractFramesResponse                 = pb.ExtractFramesResponse
	TranscodeMediaRequest                 = pb.TranscodeMediaRequest
	TranscodeMediaResponse                = pb.TranscodeMediaResponse
	CreateCollabDocumentRequest           = pb.CreateCollabDocumentRequest
	CreateCollabDocumentRequest_Markdown  = pb.CreateCollabDocumentRequest_Markdown
	CreateCollabDocumentRequest_BlockJson = pb.CreateCollabDocumentRequest_BlockJson
	CreateCollabDocumentResponse          = pb.CreateCollabDocumentResponse
	ApplyCollabUpdatesRequest             = pb.ApplyCollabUpdatesRequest
	ApplyCollabUpdatesResponse            = pb.ApplyCollabUpdatesResponse
	SyncCollabDocumentRequest             = pb.SyncCollabDocumentRequest
	SyncCollabDocumentResponse            = pb.SyncCollabDocumentResponse
	CompressCollabUpdatesRequest          = pb.CompressCollabUpdatesRequest
	CompressCollabUpdatesResponse         = pb.CompressCollabUpdatesResponse
	ProjectCollabDocumentRequest          = pb.ProjectCollabDocumentRequest
	ProjectCollabDocumentResponse         = pb.ProjectCollabDocumentResponse
	CollabInsertText                      = pb.CollabInsertText
	CollabDeleteText                      = pb.CollabDeleteText
	EditCollabDocumentRequest             = pb.EditCollabDocumentRequest
	EditCollabDocumentRequest_Insert      = pb.EditCollabDocumentRequest_Insert
	EditCollabDocumentRequest_Delete      = pb.EditCollabDocumentRequest_Delete
	EditCollabDocumentResponse            = pb.EditCollabDocumentResponse
	FtsSyncDrainRequest                   = pb.FtsSyncDrainRequest
	FtsSyncDrainResponse                  = pb.FtsSyncDrainResponse
	FtsSyncStatusRequest                  = pb.FtsSyncStatusRequest
	FtsSyncStatusResponse                 = pb.FtsSyncStatusResponse
	FtsOutboxEntityStats                  = pb.FtsOutboxEntityStats
	FtsOutboxStats                        = pb.FtsOutboxStats
	FtsGenerationSummary                  = pb.FtsGenerationSummary
	FtsEntityGenerationStatus             = pb.FtsEntityGenerationStatus
	FtsReindexStatusRequest               = pb.FtsReindexStatusRequest
	FtsReindexStatusResponse              = pb.FtsReindexStatusResponse

	WorkerServiceClient              = pb.WorkerServiceClient
	WorkerServiceServer              = pb.WorkerServiceServer
	UnimplementedWorkerServiceServer = pb.UnimplementedWorkerServiceServer
	UnsafeWorkerServiceServer        = pb.UnsafeWorkerServiceServer
)

const (
	WorkerService_ParseDocument_FullMethodName  = pb.WorkerService_ParseDocument_FullMethodName
	WorkerService_ChunkDocument_FullMethodName  = pb.WorkerService_ChunkDocument_FullMethodName
	WorkerService_CountTokens_FullMethodName    = pb.WorkerService_CountTokens_FullMethodName
	WorkerService_ProbeImage_FullMethodName     = pb.WorkerService_ProbeImage_FullMethodName
	WorkerService_ResizeImage_FullMethodName    = pb.WorkerService_ResizeImage_FullMethodName
	WorkerService_ThumbnailImage_FullMethodName = pb.WorkerService_ThumbnailImage_FullMethodName
	WorkerService_ConvertImage_FullMethodName   = pb.WorkerService_ConvertImage_FullMethodName
	WorkerService_BlurHashImage_FullMethodName  = pb.WorkerService_BlurHashImage_FullMethodName
	WorkerService_ProbeMedia_FullMethodName     = pb.WorkerService_ProbeMedia_FullMethodName
	WorkerService_ExtractFrames_FullMethodName  = pb.WorkerService_ExtractFrames_FullMethodName
	WorkerService_TranscodeMedia_FullMethodName = pb.WorkerService_TranscodeMedia_FullMethodName

	WorkerService_CreateCollabDocument_FullMethodName  = pb.WorkerService_CreateCollabDocument_FullMethodName
	WorkerService_ApplyCollabUpdates_FullMethodName    = pb.WorkerService_ApplyCollabUpdates_FullMethodName
	WorkerService_SyncCollabDocument_FullMethodName    = pb.WorkerService_SyncCollabDocument_FullMethodName
	WorkerService_CompressCollabUpdates_FullMethodName = pb.WorkerService_CompressCollabUpdates_FullMethodName
	WorkerService_ProjectCollabDocument_FullMethodName = pb.WorkerService_ProjectCollabDocument_FullMethodName
	WorkerService_EditCollabDocument_FullMethodName    = pb.WorkerService_EditCollabDocument_FullMethodName

	WorkerService_FtsSyncDrain_FullMethodName     = pb.WorkerService_FtsSyncDrain_FullMethodName
	WorkerService_FtsSyncStatus_FullMethodName    = pb.WorkerService_FtsSyncStatus_FullMethodName
	WorkerService_FtsReindexStatus_FullMethodName = pb.WorkerService_FtsReindexStatus_FullMethodName
)

var WorkerService_ServiceDesc = pb.WorkerService_ServiceDesc

// NewWorkerServiceClient forwards to the generated constructor.
func NewWorkerServiceClient(cc grpc.ClientConnInterface) WorkerServiceClient {
	return pb.NewWorkerServiceClient(cc)
}

// RegisterWorkerServiceServer forwards to the generated registration helper.
func RegisterWorkerServiceServer(s grpc.ServiceRegistrar, srv WorkerServiceServer) {
	pb.RegisterWorkerServiceServer(s, srv)
}
