// @generated
/// Generated client implementations.
pub mod conversation_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct ConversationServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ConversationServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> ConversationServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> ConversationServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            ConversationServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn get_topic_detail(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicDetailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicDetailResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicDetail",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicDetail",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn query_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::QueryTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::QueryTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/QueryTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "QueryTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topics_by_ids(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicsByIdsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicsByIdsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicsByIds",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicsByIds",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_topic(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateTopicResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/CreateTopic",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "CreateTopic",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn batch_create_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::BatchCreateTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchCreateTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/BatchCreateTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "BatchCreateTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_topic(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/UpdateTopic",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "UpdateTopic",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_topic_metadata(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateTopicMetadataRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicMetadataResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/UpdateTopicMetadata",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "UpdateTopicMetadata",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn mark_topic_read(
            &mut self,
            request: impl tonic::IntoRequest<super::MarkTopicReadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkTopicReadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/MarkTopicRead",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "MarkTopicRead",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_topic(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteTopicResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DeleteTopic",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DeleteTopic",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn batch_delete_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::BatchDeleteTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchDeleteTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/BatchDeleteTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "BatchDeleteTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_all_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteAllTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteAllTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DeleteAllTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DeleteAllTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn batch_delete_topics_by_session_id(
            &mut self,
            request: impl tonic::IntoRequest<super::BatchDeleteTopicsBySessionIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchDeleteTopicsBySessionIdResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/BatchDeleteTopicsBySessionId",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "BatchDeleteTopicsBySessionId",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn batch_delete_topics_by_group_id(
            &mut self,
            request: impl tonic::IntoRequest<super::BatchDeleteTopicsByGroupIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchDeleteTopicsByGroupIdResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/BatchDeleteTopicsByGroupId",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "BatchDeleteTopicsByGroupId",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn batch_delete_topics_by_agent_id(
            &mut self,
            request: impl tonic::IntoRequest<super::BatchDeleteTopicsByAgentIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchDeleteTopicsByAgentIdResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/BatchDeleteTopicsByAgentId",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "BatchDeleteTopicsByAgentId",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn soft_delete_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::SoftDeleteTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/SoftDeleteTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "SoftDeleteTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn soft_delete_all_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::SoftDeleteAllTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteAllTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/SoftDeleteAllTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "SoftDeleteAllTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn soft_delete_topics_by_session_id(
            &mut self,
            request: impl tonic::IntoRequest<super::SoftDeleteTopicsBySessionIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteTopicsBySessionIdResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/SoftDeleteTopicsBySessionId",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "SoftDeleteTopicsBySessionId",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn soft_delete_topics_by_group_id(
            &mut self,
            request: impl tonic::IntoRequest<super::SoftDeleteTopicsByGroupIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteTopicsByGroupIdResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/SoftDeleteTopicsByGroupId",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "SoftDeleteTopicsByGroupId",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn restore_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::RestoreTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/RestoreTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "RestoreTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_trashed_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::ListTrashedTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTrashedTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ListTrashedTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ListTrashedTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn purge_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::PurgeTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PurgeTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/PurgeTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "PurgeTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn count_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::CountTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CountTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/CountTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "CountTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn has_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::HasTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::HasTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/HasTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "HasTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn has_topic_files(
            &mut self,
            request: impl tonic::IntoRequest<super::HasTopicFilesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::HasTopicFilesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/HasTopicFiles",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "HasTopicFiles",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_max_task_duration(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMaxTaskDurationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMaxTaskDurationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetMaxTaskDuration",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetMaxTaskDuration",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn rank_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::RankTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RankTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/RankTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "RankTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn recent_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::RecentTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecentTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/RecentTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "RecentTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn search_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::SearchTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SearchTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/SearchTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "SearchTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_transcript(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicTranscriptRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicTranscriptResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicTranscript",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicTranscript",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_context(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicContextRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicContextResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicContext",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicContext",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_transcript_operation(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicTranscriptOperationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicTranscriptOperationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicTranscriptOperation",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicTranscriptOperation",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn clone_topic(
            &mut self,
            request: impl tonic::IntoRequest<super::CloneTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CloneTopicResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/CloneTopic",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "CloneTopic",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn fork_topic(
            &mut self,
            request: impl tonic::IntoRequest<super::ForkTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ForkTopicResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ForkTopic",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ForkTopic",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn branch_topic_at_message(
            &mut self,
            request: impl tonic::IntoRequest<super::BranchTopicAtMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BranchTopicAtMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/BranchTopicAtMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "BranchTopicAtMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn import_topic(
            &mut self,
            request: impl tonic::IntoRequest<super::ImportTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ImportTopicResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ImportTopic",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ImportTopic",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_topic_model(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateTopicModelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicModelResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/UpdateTopicModel",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "UpdateTopicModel",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn batch_move_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::BatchMoveTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchMoveTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/BatchMoveTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "BatchMoveTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn cancel_rate_limit_continuation(
            &mut self,
            request: impl tonic::IntoRequest<super::CancelRateLimitContinuationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CancelRateLimitContinuationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/CancelRateLimitContinuation",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "CancelRateLimitContinuation",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn settle_running_operation(
            &mut self,
            request: impl tonic::IntoRequest<super::SettleRunningOperationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SettleRunningOperationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/SettleRunningOperation",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "SettleRunningOperation",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn issue_worktree_receipt(
            &mut self,
            request: impl tonic::IntoRequest<super::IssueWorktreeReceiptRequest>,
        ) -> std::result::Result<
            tonic::Response<super::IssueWorktreeReceiptResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/IssueWorktreeReceipt",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "IssueWorktreeReceipt",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn discard_owned_worktree(
            &mut self,
            request: impl tonic::IntoRequest<super::DiscardOwnedWorktreeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DiscardOwnedWorktreeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DiscardOwnedWorktree",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DiscardOwnedWorktree",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn keep_owned_worktree(
            &mut self,
            request: impl tonic::IntoRequest<super::KeepOwnedWorktreeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::KeepOwnedWorktreeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/KeepOwnedWorktree",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "KeepOwnedWorktree",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn claim_local_worktree_cleanups(
            &mut self,
            request: impl tonic::IntoRequest<super::ClaimLocalWorktreeCleanupsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ClaimLocalWorktreeCleanupsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ClaimLocalWorktreeCleanups",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ClaimLocalWorktreeCleanups",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn report_owned_worktree_cleanup(
            &mut self,
            request: impl tonic::IntoRequest<super::ReportOwnedWorktreeCleanupRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReportOwnedWorktreeCleanupResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ReportOwnedWorktreeCleanup",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ReportOwnedWorktreeCleanup",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn restore_owned_worktree(
            &mut self,
            request: impl tonic::IntoRequest<super::RestoreOwnedWorktreeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreOwnedWorktreeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/RestoreOwnedWorktree",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "RestoreOwnedWorktree",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_message_detail(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMessageDetailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessageDetailResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetMessageDetail",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetMessageDetail",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_messages_by_ids(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMessagesByIdsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessagesByIdsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetMessagesByIds",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetMessagesByIds",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_messages_by_session_id(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMessagesBySessionIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessagesBySessionIdResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetMessagesBySessionId",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetMessagesBySessionId",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_message_by_client_id(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMessageByClientIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessageByClientIdResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetMessageByClientId",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetMessageByClientId",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_message_tree(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicMessageTreeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicMessageTreeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicMessageTree",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicMessageTree",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_message_children(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMessageChildrenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessageChildrenResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetMessageChildren",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetMessageChildren",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn check_message_descendant(
            &mut self,
            request: impl tonic::IntoRequest<super::CheckMessageDescendantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CheckMessageDescendantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/CheckMessageDescendant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "CheckMessageDescendant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_message(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/CreateMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "CreateMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn batch_create_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::BatchCreateMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchCreateMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/BatchCreateMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "BatchCreateMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_message(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/UpdateMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "UpdateMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_message_metadata(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateMessageMetadataRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMessageMetadataResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/UpdateMessageMetadata",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "UpdateMessageMetadata",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_message(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DeleteMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DeleteMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DeleteMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DeleteMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_all_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteAllMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteAllMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DeleteAllMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DeleteAllMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn soft_delete_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::SoftDeleteMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/SoftDeleteMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "SoftDeleteMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn restore_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::RestoreMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/RestoreMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "RestoreMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_trashed_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::ListTrashedMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTrashedMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ListTrashedMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ListTrashedMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn purge_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::PurgeMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PurgeMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/PurgeMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "PurgeMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::GetThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_threads(
            &mut self,
            request: impl tonic::IntoRequest<super::ListThreadsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListThreadsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ListThreads",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ListThreads",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/CreateThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "CreateThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/UpdateThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "UpdateThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DeleteThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DeleteThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_all_threads(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteAllThreadsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteAllThreadsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DeleteAllThreads",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DeleteAllThreads",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn enable_topic_share(
            &mut self,
            request: impl tonic::IntoRequest<super::EnableTopicShareRequest>,
        ) -> std::result::Result<
            tonic::Response<super::EnableTopicShareResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/EnableTopicShare",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "EnableTopicShare",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn disable_topic_share(
            &mut self,
            request: impl tonic::IntoRequest<super::DisableTopicShareRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DisableTopicShareResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DisableTopicShare",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DisableTopicShare",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_share(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicShareRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicShareResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicShare",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicShare",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_topic_share_visibility(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateTopicShareVisibilityRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicShareVisibilityResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/UpdateTopicShareVisibility",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "UpdateTopicShareVisibility",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_share_access(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicShareAccessRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicShareAccessResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicShareAccess",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicShareAccess",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn record_topic_share_view(
            &mut self,
            request: impl tonic::IntoRequest<super::RecordTopicShareViewRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecordTopicShareViewResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/RecordTopicShareView",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "RecordTopicShareView",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_comment(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicCommentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicComment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicComment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_topic_comment_threads(
            &mut self,
            request: impl tonic::IntoRequest<super::ListTopicCommentThreadsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTopicCommentThreadsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ListTopicCommentThreads",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ListTopicCommentThreads",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_topic_comment_replies(
            &mut self,
            request: impl tonic::IntoRequest<super::ListTopicCommentRepliesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTopicCommentRepliesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ListTopicCommentReplies",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ListTopicCommentReplies",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_topic_comment(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateTopicCommentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/CreateTopicComment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "CreateTopicComment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_topic_comment(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicCommentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/UpdateTopicComment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "UpdateTopicComment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_topic_comment(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteTopicCommentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DeleteTopicComment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DeleteTopicComment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn restore_topic_comment(
            &mut self,
            request: impl tonic::IntoRequest<super::RestoreTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreTopicCommentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/RestoreTopicComment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "RestoreTopicComment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_comment_summary(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicCommentSummaryRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicCommentSummaryResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicCommentSummary",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicCommentSummary",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn associate_topic_document(
            &mut self,
            request: impl tonic::IntoRequest<super::AssociateTopicDocumentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AssociateTopicDocumentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/AssociateTopicDocument",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "AssociateTopicDocument",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn disassociate_topic_document(
            &mut self,
            request: impl tonic::IntoRequest<super::DisassociateTopicDocumentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DisassociateTopicDocumentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/DisassociateTopicDocument",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "DisassociateTopicDocument",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_topic_document(
            &mut self,
            request: impl tonic::IntoRequest<super::GetTopicDocumentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicDocumentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/GetTopicDocument",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "GetTopicDocument",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_topic_documents(
            &mut self,
            request: impl tonic::IntoRequest<super::ListTopicDocumentsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTopicDocumentsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ListTopicDocuments",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ListTopicDocuments",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_document_topics(
            &mut self,
            request: impl tonic::IntoRequest<super::ListDocumentTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListDocumentTopicsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ConversationService/ListDocumentTopics",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ConversationService",
                        "ListDocumentTopics",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod conversation_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ConversationServiceServer.
    #[async_trait]
    pub trait ConversationService: std::marker::Send + std::marker::Sync + 'static {
        async fn get_topic_detail(
            &self,
            request: tonic::Request<super::GetTopicDetailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicDetailResponse>,
            tonic::Status,
        >;
        async fn get_topics(
            &self,
            request: tonic::Request<super::GetTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicsResponse>,
            tonic::Status,
        >;
        async fn query_topics(
            &self,
            request: tonic::Request<super::QueryTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::QueryTopicsResponse>,
            tonic::Status,
        >;
        async fn get_topics_by_ids(
            &self,
            request: tonic::Request<super::GetTopicsByIdsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicsByIdsResponse>,
            tonic::Status,
        >;
        async fn create_topic(
            &self,
            request: tonic::Request<super::CreateTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateTopicResponse>,
            tonic::Status,
        >;
        async fn batch_create_topics(
            &self,
            request: tonic::Request<super::BatchCreateTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchCreateTopicsResponse>,
            tonic::Status,
        >;
        async fn update_topic(
            &self,
            request: tonic::Request<super::UpdateTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicResponse>,
            tonic::Status,
        >;
        async fn update_topic_metadata(
            &self,
            request: tonic::Request<super::UpdateTopicMetadataRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicMetadataResponse>,
            tonic::Status,
        >;
        async fn mark_topic_read(
            &self,
            request: tonic::Request<super::MarkTopicReadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkTopicReadResponse>,
            tonic::Status,
        >;
        async fn delete_topic(
            &self,
            request: tonic::Request<super::DeleteTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteTopicResponse>,
            tonic::Status,
        >;
        async fn batch_delete_topics(
            &self,
            request: tonic::Request<super::BatchDeleteTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchDeleteTopicsResponse>,
            tonic::Status,
        >;
        async fn delete_all_topics(
            &self,
            request: tonic::Request<super::DeleteAllTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteAllTopicsResponse>,
            tonic::Status,
        >;
        async fn batch_delete_topics_by_session_id(
            &self,
            request: tonic::Request<super::BatchDeleteTopicsBySessionIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchDeleteTopicsBySessionIdResponse>,
            tonic::Status,
        >;
        async fn batch_delete_topics_by_group_id(
            &self,
            request: tonic::Request<super::BatchDeleteTopicsByGroupIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchDeleteTopicsByGroupIdResponse>,
            tonic::Status,
        >;
        async fn batch_delete_topics_by_agent_id(
            &self,
            request: tonic::Request<super::BatchDeleteTopicsByAgentIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchDeleteTopicsByAgentIdResponse>,
            tonic::Status,
        >;
        async fn soft_delete_topics(
            &self,
            request: tonic::Request<super::SoftDeleteTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteTopicsResponse>,
            tonic::Status,
        >;
        async fn soft_delete_all_topics(
            &self,
            request: tonic::Request<super::SoftDeleteAllTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteAllTopicsResponse>,
            tonic::Status,
        >;
        async fn soft_delete_topics_by_session_id(
            &self,
            request: tonic::Request<super::SoftDeleteTopicsBySessionIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteTopicsBySessionIdResponse>,
            tonic::Status,
        >;
        async fn soft_delete_topics_by_group_id(
            &self,
            request: tonic::Request<super::SoftDeleteTopicsByGroupIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteTopicsByGroupIdResponse>,
            tonic::Status,
        >;
        async fn restore_topics(
            &self,
            request: tonic::Request<super::RestoreTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreTopicsResponse>,
            tonic::Status,
        >;
        async fn list_trashed_topics(
            &self,
            request: tonic::Request<super::ListTrashedTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTrashedTopicsResponse>,
            tonic::Status,
        >;
        async fn purge_topics(
            &self,
            request: tonic::Request<super::PurgeTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PurgeTopicsResponse>,
            tonic::Status,
        >;
        async fn count_topics(
            &self,
            request: tonic::Request<super::CountTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CountTopicsResponse>,
            tonic::Status,
        >;
        async fn has_topics(
            &self,
            request: tonic::Request<super::HasTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::HasTopicsResponse>,
            tonic::Status,
        >;
        async fn has_topic_files(
            &self,
            request: tonic::Request<super::HasTopicFilesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::HasTopicFilesResponse>,
            tonic::Status,
        >;
        async fn get_max_task_duration(
            &self,
            request: tonic::Request<super::GetMaxTaskDurationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMaxTaskDurationResponse>,
            tonic::Status,
        >;
        async fn rank_topics(
            &self,
            request: tonic::Request<super::RankTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RankTopicsResponse>,
            tonic::Status,
        >;
        async fn recent_topics(
            &self,
            request: tonic::Request<super::RecentTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecentTopicsResponse>,
            tonic::Status,
        >;
        async fn search_topics(
            &self,
            request: tonic::Request<super::SearchTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SearchTopicsResponse>,
            tonic::Status,
        >;
        async fn get_topic_transcript(
            &self,
            request: tonic::Request<super::GetTopicTranscriptRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicTranscriptResponse>,
            tonic::Status,
        >;
        async fn get_topic_context(
            &self,
            request: tonic::Request<super::GetTopicContextRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicContextResponse>,
            tonic::Status,
        >;
        async fn get_topic_transcript_operation(
            &self,
            request: tonic::Request<super::GetTopicTranscriptOperationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicTranscriptOperationResponse>,
            tonic::Status,
        >;
        async fn clone_topic(
            &self,
            request: tonic::Request<super::CloneTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CloneTopicResponse>,
            tonic::Status,
        >;
        async fn fork_topic(
            &self,
            request: tonic::Request<super::ForkTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ForkTopicResponse>,
            tonic::Status,
        >;
        async fn branch_topic_at_message(
            &self,
            request: tonic::Request<super::BranchTopicAtMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BranchTopicAtMessageResponse>,
            tonic::Status,
        >;
        async fn import_topic(
            &self,
            request: tonic::Request<super::ImportTopicRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ImportTopicResponse>,
            tonic::Status,
        >;
        async fn update_topic_model(
            &self,
            request: tonic::Request<super::UpdateTopicModelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicModelResponse>,
            tonic::Status,
        >;
        async fn batch_move_topics(
            &self,
            request: tonic::Request<super::BatchMoveTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchMoveTopicsResponse>,
            tonic::Status,
        >;
        async fn cancel_rate_limit_continuation(
            &self,
            request: tonic::Request<super::CancelRateLimitContinuationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CancelRateLimitContinuationResponse>,
            tonic::Status,
        >;
        async fn settle_running_operation(
            &self,
            request: tonic::Request<super::SettleRunningOperationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SettleRunningOperationResponse>,
            tonic::Status,
        >;
        async fn issue_worktree_receipt(
            &self,
            request: tonic::Request<super::IssueWorktreeReceiptRequest>,
        ) -> std::result::Result<
            tonic::Response<super::IssueWorktreeReceiptResponse>,
            tonic::Status,
        >;
        async fn discard_owned_worktree(
            &self,
            request: tonic::Request<super::DiscardOwnedWorktreeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DiscardOwnedWorktreeResponse>,
            tonic::Status,
        >;
        async fn keep_owned_worktree(
            &self,
            request: tonic::Request<super::KeepOwnedWorktreeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::KeepOwnedWorktreeResponse>,
            tonic::Status,
        >;
        async fn claim_local_worktree_cleanups(
            &self,
            request: tonic::Request<super::ClaimLocalWorktreeCleanupsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ClaimLocalWorktreeCleanupsResponse>,
            tonic::Status,
        >;
        async fn report_owned_worktree_cleanup(
            &self,
            request: tonic::Request<super::ReportOwnedWorktreeCleanupRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReportOwnedWorktreeCleanupResponse>,
            tonic::Status,
        >;
        async fn restore_owned_worktree(
            &self,
            request: tonic::Request<super::RestoreOwnedWorktreeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreOwnedWorktreeResponse>,
            tonic::Status,
        >;
        async fn get_message_detail(
            &self,
            request: tonic::Request<super::GetMessageDetailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessageDetailResponse>,
            tonic::Status,
        >;
        async fn get_messages_by_ids(
            &self,
            request: tonic::Request<super::GetMessagesByIdsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessagesByIdsResponse>,
            tonic::Status,
        >;
        async fn get_messages(
            &self,
            request: tonic::Request<super::GetMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessagesResponse>,
            tonic::Status,
        >;
        async fn get_messages_by_session_id(
            &self,
            request: tonic::Request<super::GetMessagesBySessionIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessagesBySessionIdResponse>,
            tonic::Status,
        >;
        async fn get_message_by_client_id(
            &self,
            request: tonic::Request<super::GetMessageByClientIdRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessageByClientIdResponse>,
            tonic::Status,
        >;
        async fn get_topic_message_tree(
            &self,
            request: tonic::Request<super::GetTopicMessageTreeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicMessageTreeResponse>,
            tonic::Status,
        >;
        async fn get_message_children(
            &self,
            request: tonic::Request<super::GetMessageChildrenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessageChildrenResponse>,
            tonic::Status,
        >;
        async fn check_message_descendant(
            &self,
            request: tonic::Request<super::CheckMessageDescendantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CheckMessageDescendantResponse>,
            tonic::Status,
        >;
        async fn create_message(
            &self,
            request: tonic::Request<super::CreateMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateMessageResponse>,
            tonic::Status,
        >;
        async fn batch_create_messages(
            &self,
            request: tonic::Request<super::BatchCreateMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BatchCreateMessagesResponse>,
            tonic::Status,
        >;
        async fn update_message(
            &self,
            request: tonic::Request<super::UpdateMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMessageResponse>,
            tonic::Status,
        >;
        async fn update_message_metadata(
            &self,
            request: tonic::Request<super::UpdateMessageMetadataRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMessageMetadataResponse>,
            tonic::Status,
        >;
        async fn delete_message(
            &self,
            request: tonic::Request<super::DeleteMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMessageResponse>,
            tonic::Status,
        >;
        async fn delete_messages(
            &self,
            request: tonic::Request<super::DeleteMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMessagesResponse>,
            tonic::Status,
        >;
        async fn delete_all_messages(
            &self,
            request: tonic::Request<super::DeleteAllMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteAllMessagesResponse>,
            tonic::Status,
        >;
        async fn soft_delete_messages(
            &self,
            request: tonic::Request<super::SoftDeleteMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SoftDeleteMessagesResponse>,
            tonic::Status,
        >;
        async fn restore_messages(
            &self,
            request: tonic::Request<super::RestoreMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreMessagesResponse>,
            tonic::Status,
        >;
        async fn list_trashed_messages(
            &self,
            request: tonic::Request<super::ListTrashedMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTrashedMessagesResponse>,
            tonic::Status,
        >;
        async fn purge_messages(
            &self,
            request: tonic::Request<super::PurgeMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PurgeMessagesResponse>,
            tonic::Status,
        >;
        async fn get_thread(
            &self,
            request: tonic::Request<super::GetThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetThreadResponse>,
            tonic::Status,
        >;
        async fn list_threads(
            &self,
            request: tonic::Request<super::ListThreadsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListThreadsResponse>,
            tonic::Status,
        >;
        async fn create_thread(
            &self,
            request: tonic::Request<super::CreateThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateThreadResponse>,
            tonic::Status,
        >;
        async fn update_thread(
            &self,
            request: tonic::Request<super::UpdateThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateThreadResponse>,
            tonic::Status,
        >;
        async fn delete_thread(
            &self,
            request: tonic::Request<super::DeleteThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteThreadResponse>,
            tonic::Status,
        >;
        async fn delete_all_threads(
            &self,
            request: tonic::Request<super::DeleteAllThreadsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteAllThreadsResponse>,
            tonic::Status,
        >;
        async fn enable_topic_share(
            &self,
            request: tonic::Request<super::EnableTopicShareRequest>,
        ) -> std::result::Result<
            tonic::Response<super::EnableTopicShareResponse>,
            tonic::Status,
        >;
        async fn disable_topic_share(
            &self,
            request: tonic::Request<super::DisableTopicShareRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DisableTopicShareResponse>,
            tonic::Status,
        >;
        async fn get_topic_share(
            &self,
            request: tonic::Request<super::GetTopicShareRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicShareResponse>,
            tonic::Status,
        >;
        async fn update_topic_share_visibility(
            &self,
            request: tonic::Request<super::UpdateTopicShareVisibilityRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicShareVisibilityResponse>,
            tonic::Status,
        >;
        async fn get_topic_share_access(
            &self,
            request: tonic::Request<super::GetTopicShareAccessRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicShareAccessResponse>,
            tonic::Status,
        >;
        async fn record_topic_share_view(
            &self,
            request: tonic::Request<super::RecordTopicShareViewRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecordTopicShareViewResponse>,
            tonic::Status,
        >;
        async fn get_topic_comment(
            &self,
            request: tonic::Request<super::GetTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicCommentResponse>,
            tonic::Status,
        >;
        async fn list_topic_comment_threads(
            &self,
            request: tonic::Request<super::ListTopicCommentThreadsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTopicCommentThreadsResponse>,
            tonic::Status,
        >;
        async fn list_topic_comment_replies(
            &self,
            request: tonic::Request<super::ListTopicCommentRepliesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTopicCommentRepliesResponse>,
            tonic::Status,
        >;
        async fn create_topic_comment(
            &self,
            request: tonic::Request<super::CreateTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateTopicCommentResponse>,
            tonic::Status,
        >;
        async fn update_topic_comment(
            &self,
            request: tonic::Request<super::UpdateTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateTopicCommentResponse>,
            tonic::Status,
        >;
        async fn delete_topic_comment(
            &self,
            request: tonic::Request<super::DeleteTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteTopicCommentResponse>,
            tonic::Status,
        >;
        async fn restore_topic_comment(
            &self,
            request: tonic::Request<super::RestoreTopicCommentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreTopicCommentResponse>,
            tonic::Status,
        >;
        async fn get_topic_comment_summary(
            &self,
            request: tonic::Request<super::GetTopicCommentSummaryRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicCommentSummaryResponse>,
            tonic::Status,
        >;
        async fn associate_topic_document(
            &self,
            request: tonic::Request<super::AssociateTopicDocumentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AssociateTopicDocumentResponse>,
            tonic::Status,
        >;
        async fn disassociate_topic_document(
            &self,
            request: tonic::Request<super::DisassociateTopicDocumentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DisassociateTopicDocumentResponse>,
            tonic::Status,
        >;
        async fn get_topic_document(
            &self,
            request: tonic::Request<super::GetTopicDocumentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetTopicDocumentResponse>,
            tonic::Status,
        >;
        async fn list_topic_documents(
            &self,
            request: tonic::Request<super::ListTopicDocumentsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTopicDocumentsResponse>,
            tonic::Status,
        >;
        async fn list_document_topics(
            &self,
            request: tonic::Request<super::ListDocumentTopicsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListDocumentTopicsResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ConversationServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ConversationServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>> for ConversationServiceServer<T>
    where
        T: ConversationService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.ConversationService/GetTopicDetail" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicDetailSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicDetailRequest>
                    for GetTopicDetailSvc<T> {
                        type Response = super::GetTopicDetailResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicDetailRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_detail(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicDetailSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopics" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicsRequest>
                    for GetTopicsSvc<T> {
                        type Response = super::GetTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/QueryTopics" => {
                    #[allow(non_camel_case_types)]
                    struct QueryTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::QueryTopicsRequest>
                    for QueryTopicsSvc<T> {
                        type Response = super::QueryTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::QueryTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::query_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = QueryTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicsByIds" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicsByIdsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicsByIdsRequest>
                    for GetTopicsByIdsSvc<T> {
                        type Response = super::GetTopicsByIdsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicsByIdsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topics_by_ids(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicsByIdsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/CreateTopic" => {
                    #[allow(non_camel_case_types)]
                    struct CreateTopicSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::CreateTopicRequest>
                    for CreateTopicSvc<T> {
                        type Response = super::CreateTopicResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateTopicRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::create_topic(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateTopicSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/BatchCreateTopics" => {
                    #[allow(non_camel_case_types)]
                    struct BatchCreateTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::BatchCreateTopicsRequest>
                    for BatchCreateTopicsSvc<T> {
                        type Response = super::BatchCreateTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::BatchCreateTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::batch_create_topics(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BatchCreateTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/UpdateTopic" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateTopicSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::UpdateTopicRequest>
                    for UpdateTopicSvc<T> {
                        type Response = super::UpdateTopicResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateTopicRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::update_topic(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateTopicSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/UpdateTopicMetadata" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateTopicMetadataSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::UpdateTopicMetadataRequest>
                    for UpdateTopicMetadataSvc<T> {
                        type Response = super::UpdateTopicMetadataResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateTopicMetadataRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::update_topic_metadata(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateTopicMetadataSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/MarkTopicRead" => {
                    #[allow(non_camel_case_types)]
                    struct MarkTopicReadSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::MarkTopicReadRequest>
                    for MarkTopicReadSvc<T> {
                        type Response = super::MarkTopicReadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MarkTopicReadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::mark_topic_read(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = MarkTopicReadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DeleteTopic" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteTopicSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DeleteTopicRequest>
                    for DeleteTopicSvc<T> {
                        type Response = super::DeleteTopicResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteTopicRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::delete_topic(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteTopicSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/BatchDeleteTopics" => {
                    #[allow(non_camel_case_types)]
                    struct BatchDeleteTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::BatchDeleteTopicsRequest>
                    for BatchDeleteTopicsSvc<T> {
                        type Response = super::BatchDeleteTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::BatchDeleteTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::batch_delete_topics(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BatchDeleteTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DeleteAllTopics" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteAllTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DeleteAllTopicsRequest>
                    for DeleteAllTopicsSvc<T> {
                        type Response = super::DeleteAllTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteAllTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::delete_all_topics(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteAllTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/BatchDeleteTopicsBySessionId" => {
                    #[allow(non_camel_case_types)]
                    struct BatchDeleteTopicsBySessionIdSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::BatchDeleteTopicsBySessionIdRequest,
                    > for BatchDeleteTopicsBySessionIdSvc<T> {
                        type Response = super::BatchDeleteTopicsBySessionIdResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::BatchDeleteTopicsBySessionIdRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::batch_delete_topics_by_session_id(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BatchDeleteTopicsBySessionIdSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/BatchDeleteTopicsByGroupId" => {
                    #[allow(non_camel_case_types)]
                    struct BatchDeleteTopicsByGroupIdSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::BatchDeleteTopicsByGroupIdRequest,
                    > for BatchDeleteTopicsByGroupIdSvc<T> {
                        type Response = super::BatchDeleteTopicsByGroupIdResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::BatchDeleteTopicsByGroupIdRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::batch_delete_topics_by_group_id(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BatchDeleteTopicsByGroupIdSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/BatchDeleteTopicsByAgentId" => {
                    #[allow(non_camel_case_types)]
                    struct BatchDeleteTopicsByAgentIdSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::BatchDeleteTopicsByAgentIdRequest,
                    > for BatchDeleteTopicsByAgentIdSvc<T> {
                        type Response = super::BatchDeleteTopicsByAgentIdResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::BatchDeleteTopicsByAgentIdRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::batch_delete_topics_by_agent_id(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BatchDeleteTopicsByAgentIdSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/SoftDeleteTopics" => {
                    #[allow(non_camel_case_types)]
                    struct SoftDeleteTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::SoftDeleteTopicsRequest>
                    for SoftDeleteTopicsSvc<T> {
                        type Response = super::SoftDeleteTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SoftDeleteTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::soft_delete_topics(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SoftDeleteTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/SoftDeleteAllTopics" => {
                    #[allow(non_camel_case_types)]
                    struct SoftDeleteAllTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::SoftDeleteAllTopicsRequest>
                    for SoftDeleteAllTopicsSvc<T> {
                        type Response = super::SoftDeleteAllTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SoftDeleteAllTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::soft_delete_all_topics(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SoftDeleteAllTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/SoftDeleteTopicsBySessionId" => {
                    #[allow(non_camel_case_types)]
                    struct SoftDeleteTopicsBySessionIdSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::SoftDeleteTopicsBySessionIdRequest,
                    > for SoftDeleteTopicsBySessionIdSvc<T> {
                        type Response = super::SoftDeleteTopicsBySessionIdResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::SoftDeleteTopicsBySessionIdRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::soft_delete_topics_by_session_id(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SoftDeleteTopicsBySessionIdSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/SoftDeleteTopicsByGroupId" => {
                    #[allow(non_camel_case_types)]
                    struct SoftDeleteTopicsByGroupIdSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::SoftDeleteTopicsByGroupIdRequest,
                    > for SoftDeleteTopicsByGroupIdSvc<T> {
                        type Response = super::SoftDeleteTopicsByGroupIdResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::SoftDeleteTopicsByGroupIdRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::soft_delete_topics_by_group_id(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SoftDeleteTopicsByGroupIdSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/RestoreTopics" => {
                    #[allow(non_camel_case_types)]
                    struct RestoreTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::RestoreTopicsRequest>
                    for RestoreTopicsSvc<T> {
                        type Response = super::RestoreTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RestoreTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::restore_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RestoreTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ListTrashedTopics" => {
                    #[allow(non_camel_case_types)]
                    struct ListTrashedTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ListTrashedTopicsRequest>
                    for ListTrashedTopicsSvc<T> {
                        type Response = super::ListTrashedTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListTrashedTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::list_trashed_topics(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListTrashedTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/PurgeTopics" => {
                    #[allow(non_camel_case_types)]
                    struct PurgeTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::PurgeTopicsRequest>
                    for PurgeTopicsSvc<T> {
                        type Response = super::PurgeTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::PurgeTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::purge_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = PurgeTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/CountTopics" => {
                    #[allow(non_camel_case_types)]
                    struct CountTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::CountTopicsRequest>
                    for CountTopicsSvc<T> {
                        type Response = super::CountTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CountTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::count_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CountTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/HasTopics" => {
                    #[allow(non_camel_case_types)]
                    struct HasTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::HasTopicsRequest>
                    for HasTopicsSvc<T> {
                        type Response = super::HasTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::HasTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::has_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = HasTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/HasTopicFiles" => {
                    #[allow(non_camel_case_types)]
                    struct HasTopicFilesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::HasTopicFilesRequest>
                    for HasTopicFilesSvc<T> {
                        type Response = super::HasTopicFilesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::HasTopicFilesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::has_topic_files(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = HasTopicFilesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetMaxTaskDuration" => {
                    #[allow(non_camel_case_types)]
                    struct GetMaxTaskDurationSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetMaxTaskDurationRequest>
                    for GetMaxTaskDurationSvc<T> {
                        type Response = super::GetMaxTaskDurationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMaxTaskDurationRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_max_task_duration(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMaxTaskDurationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/RankTopics" => {
                    #[allow(non_camel_case_types)]
                    struct RankTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::RankTopicsRequest>
                    for RankTopicsSvc<T> {
                        type Response = super::RankTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RankTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::rank_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RankTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/RecentTopics" => {
                    #[allow(non_camel_case_types)]
                    struct RecentTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::RecentTopicsRequest>
                    for RecentTopicsSvc<T> {
                        type Response = super::RecentTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RecentTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::recent_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RecentTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/SearchTopics" => {
                    #[allow(non_camel_case_types)]
                    struct SearchTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::SearchTopicsRequest>
                    for SearchTopicsSvc<T> {
                        type Response = super::SearchTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SearchTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::search_topics(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SearchTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicTranscript" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicTranscriptSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicTranscriptRequest>
                    for GetTopicTranscriptSvc<T> {
                        type Response = super::GetTopicTranscriptResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicTranscriptRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_transcript(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicTranscriptSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicContext" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicContextSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicContextRequest>
                    for GetTopicContextSvc<T> {
                        type Response = super::GetTopicContextResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicContextRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_context(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicContextSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicTranscriptOperation" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicTranscriptOperationSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::GetTopicTranscriptOperationRequest,
                    > for GetTopicTranscriptOperationSvc<T> {
                        type Response = super::GetTopicTranscriptOperationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::GetTopicTranscriptOperationRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_transcript_operation(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicTranscriptOperationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/CloneTopic" => {
                    #[allow(non_camel_case_types)]
                    struct CloneTopicSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::CloneTopicRequest>
                    for CloneTopicSvc<T> {
                        type Response = super::CloneTopicResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CloneTopicRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::clone_topic(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CloneTopicSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ForkTopic" => {
                    #[allow(non_camel_case_types)]
                    struct ForkTopicSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ForkTopicRequest>
                    for ForkTopicSvc<T> {
                        type Response = super::ForkTopicResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ForkTopicRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::fork_topic(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ForkTopicSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/BranchTopicAtMessage" => {
                    #[allow(non_camel_case_types)]
                    struct BranchTopicAtMessageSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::BranchTopicAtMessageRequest>
                    for BranchTopicAtMessageSvc<T> {
                        type Response = super::BranchTopicAtMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::BranchTopicAtMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::branch_topic_at_message(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BranchTopicAtMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ImportTopic" => {
                    #[allow(non_camel_case_types)]
                    struct ImportTopicSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ImportTopicRequest>
                    for ImportTopicSvc<T> {
                        type Response = super::ImportTopicResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ImportTopicRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::import_topic(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ImportTopicSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/UpdateTopicModel" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateTopicModelSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::UpdateTopicModelRequest>
                    for UpdateTopicModelSvc<T> {
                        type Response = super::UpdateTopicModelResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateTopicModelRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::update_topic_model(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateTopicModelSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/BatchMoveTopics" => {
                    #[allow(non_camel_case_types)]
                    struct BatchMoveTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::BatchMoveTopicsRequest>
                    for BatchMoveTopicsSvc<T> {
                        type Response = super::BatchMoveTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::BatchMoveTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::batch_move_topics(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BatchMoveTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/CancelRateLimitContinuation" => {
                    #[allow(non_camel_case_types)]
                    struct CancelRateLimitContinuationSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::CancelRateLimitContinuationRequest,
                    > for CancelRateLimitContinuationSvc<T> {
                        type Response = super::CancelRateLimitContinuationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::CancelRateLimitContinuationRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::cancel_rate_limit_continuation(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CancelRateLimitContinuationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/SettleRunningOperation" => {
                    #[allow(non_camel_case_types)]
                    struct SettleRunningOperationSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::SettleRunningOperationRequest>
                    for SettleRunningOperationSvc<T> {
                        type Response = super::SettleRunningOperationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SettleRunningOperationRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::settle_running_operation(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SettleRunningOperationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/IssueWorktreeReceipt" => {
                    #[allow(non_camel_case_types)]
                    struct IssueWorktreeReceiptSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::IssueWorktreeReceiptRequest>
                    for IssueWorktreeReceiptSvc<T> {
                        type Response = super::IssueWorktreeReceiptResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::IssueWorktreeReceiptRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::issue_worktree_receipt(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = IssueWorktreeReceiptSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DiscardOwnedWorktree" => {
                    #[allow(non_camel_case_types)]
                    struct DiscardOwnedWorktreeSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DiscardOwnedWorktreeRequest>
                    for DiscardOwnedWorktreeSvc<T> {
                        type Response = super::DiscardOwnedWorktreeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DiscardOwnedWorktreeRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::discard_owned_worktree(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DiscardOwnedWorktreeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/KeepOwnedWorktree" => {
                    #[allow(non_camel_case_types)]
                    struct KeepOwnedWorktreeSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::KeepOwnedWorktreeRequest>
                    for KeepOwnedWorktreeSvc<T> {
                        type Response = super::KeepOwnedWorktreeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::KeepOwnedWorktreeRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::keep_owned_worktree(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = KeepOwnedWorktreeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ClaimLocalWorktreeCleanups" => {
                    #[allow(non_camel_case_types)]
                    struct ClaimLocalWorktreeCleanupsSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::ClaimLocalWorktreeCleanupsRequest,
                    > for ClaimLocalWorktreeCleanupsSvc<T> {
                        type Response = super::ClaimLocalWorktreeCleanupsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ClaimLocalWorktreeCleanupsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::claim_local_worktree_cleanups(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ClaimLocalWorktreeCleanupsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ReportOwnedWorktreeCleanup" => {
                    #[allow(non_camel_case_types)]
                    struct ReportOwnedWorktreeCleanupSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::ReportOwnedWorktreeCleanupRequest,
                    > for ReportOwnedWorktreeCleanupSvc<T> {
                        type Response = super::ReportOwnedWorktreeCleanupResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ReportOwnedWorktreeCleanupRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::report_owned_worktree_cleanup(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ReportOwnedWorktreeCleanupSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/RestoreOwnedWorktree" => {
                    #[allow(non_camel_case_types)]
                    struct RestoreOwnedWorktreeSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::RestoreOwnedWorktreeRequest>
                    for RestoreOwnedWorktreeSvc<T> {
                        type Response = super::RestoreOwnedWorktreeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RestoreOwnedWorktreeRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::restore_owned_worktree(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RestoreOwnedWorktreeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetMessageDetail" => {
                    #[allow(non_camel_case_types)]
                    struct GetMessageDetailSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetMessageDetailRequest>
                    for GetMessageDetailSvc<T> {
                        type Response = super::GetMessageDetailResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMessageDetailRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_message_detail(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMessageDetailSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetMessagesByIds" => {
                    #[allow(non_camel_case_types)]
                    struct GetMessagesByIdsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetMessagesByIdsRequest>
                    for GetMessagesByIdsSvc<T> {
                        type Response = super::GetMessagesByIdsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMessagesByIdsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_messages_by_ids(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMessagesByIdsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetMessages" => {
                    #[allow(non_camel_case_types)]
                    struct GetMessagesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetMessagesRequest>
                    for GetMessagesSvc<T> {
                        type Response = super::GetMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_messages(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetMessagesBySessionId" => {
                    #[allow(non_camel_case_types)]
                    struct GetMessagesBySessionIdSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetMessagesBySessionIdRequest>
                    for GetMessagesBySessionIdSvc<T> {
                        type Response = super::GetMessagesBySessionIdResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMessagesBySessionIdRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_messages_by_session_id(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMessagesBySessionIdSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetMessageByClientId" => {
                    #[allow(non_camel_case_types)]
                    struct GetMessageByClientIdSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetMessageByClientIdRequest>
                    for GetMessageByClientIdSvc<T> {
                        type Response = super::GetMessageByClientIdResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMessageByClientIdRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_message_by_client_id(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMessageByClientIdSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicMessageTree" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicMessageTreeSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicMessageTreeRequest>
                    for GetTopicMessageTreeSvc<T> {
                        type Response = super::GetTopicMessageTreeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicMessageTreeRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_message_tree(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicMessageTreeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetMessageChildren" => {
                    #[allow(non_camel_case_types)]
                    struct GetMessageChildrenSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetMessageChildrenRequest>
                    for GetMessageChildrenSvc<T> {
                        type Response = super::GetMessageChildrenResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMessageChildrenRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_message_children(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMessageChildrenSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/CheckMessageDescendant" => {
                    #[allow(non_camel_case_types)]
                    struct CheckMessageDescendantSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::CheckMessageDescendantRequest>
                    for CheckMessageDescendantSvc<T> {
                        type Response = super::CheckMessageDescendantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CheckMessageDescendantRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::check_message_descendant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CheckMessageDescendantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/CreateMessage" => {
                    #[allow(non_camel_case_types)]
                    struct CreateMessageSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::CreateMessageRequest>
                    for CreateMessageSvc<T> {
                        type Response = super::CreateMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::create_message(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/BatchCreateMessages" => {
                    #[allow(non_camel_case_types)]
                    struct BatchCreateMessagesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::BatchCreateMessagesRequest>
                    for BatchCreateMessagesSvc<T> {
                        type Response = super::BatchCreateMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::BatchCreateMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::batch_create_messages(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BatchCreateMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/UpdateMessage" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateMessageSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::UpdateMessageRequest>
                    for UpdateMessageSvc<T> {
                        type Response = super::UpdateMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::update_message(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/UpdateMessageMetadata" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateMessageMetadataSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::UpdateMessageMetadataRequest>
                    for UpdateMessageMetadataSvc<T> {
                        type Response = super::UpdateMessageMetadataResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateMessageMetadataRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::update_message_metadata(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateMessageMetadataSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DeleteMessage" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteMessageSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DeleteMessageRequest>
                    for DeleteMessageSvc<T> {
                        type Response = super::DeleteMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::delete_message(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DeleteMessages" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteMessagesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DeleteMessagesRequest>
                    for DeleteMessagesSvc<T> {
                        type Response = super::DeleteMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::delete_messages(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DeleteAllMessages" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteAllMessagesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DeleteAllMessagesRequest>
                    for DeleteAllMessagesSvc<T> {
                        type Response = super::DeleteAllMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteAllMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::delete_all_messages(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteAllMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/SoftDeleteMessages" => {
                    #[allow(non_camel_case_types)]
                    struct SoftDeleteMessagesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::SoftDeleteMessagesRequest>
                    for SoftDeleteMessagesSvc<T> {
                        type Response = super::SoftDeleteMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SoftDeleteMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::soft_delete_messages(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SoftDeleteMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/RestoreMessages" => {
                    #[allow(non_camel_case_types)]
                    struct RestoreMessagesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::RestoreMessagesRequest>
                    for RestoreMessagesSvc<T> {
                        type Response = super::RestoreMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RestoreMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::restore_messages(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RestoreMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ListTrashedMessages" => {
                    #[allow(non_camel_case_types)]
                    struct ListTrashedMessagesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ListTrashedMessagesRequest>
                    for ListTrashedMessagesSvc<T> {
                        type Response = super::ListTrashedMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListTrashedMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::list_trashed_messages(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListTrashedMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/PurgeMessages" => {
                    #[allow(non_camel_case_types)]
                    struct PurgeMessagesSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::PurgeMessagesRequest>
                    for PurgeMessagesSvc<T> {
                        type Response = super::PurgeMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::PurgeMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::purge_messages(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = PurgeMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetThread" => {
                    #[allow(non_camel_case_types)]
                    struct GetThreadSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetThreadRequest>
                    for GetThreadSvc<T> {
                        type Response = super::GetThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_thread(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ListThreads" => {
                    #[allow(non_camel_case_types)]
                    struct ListThreadsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ListThreadsRequest>
                    for ListThreadsSvc<T> {
                        type Response = super::ListThreadsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListThreadsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::list_threads(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListThreadsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/CreateThread" => {
                    #[allow(non_camel_case_types)]
                    struct CreateThreadSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::CreateThreadRequest>
                    for CreateThreadSvc<T> {
                        type Response = super::CreateThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::create_thread(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/UpdateThread" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateThreadSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::UpdateThreadRequest>
                    for UpdateThreadSvc<T> {
                        type Response = super::UpdateThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::update_thread(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DeleteThread" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteThreadSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DeleteThreadRequest>
                    for DeleteThreadSvc<T> {
                        type Response = super::DeleteThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::delete_thread(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DeleteAllThreads" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteAllThreadsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DeleteAllThreadsRequest>
                    for DeleteAllThreadsSvc<T> {
                        type Response = super::DeleteAllThreadsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteAllThreadsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::delete_all_threads(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteAllThreadsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/EnableTopicShare" => {
                    #[allow(non_camel_case_types)]
                    struct EnableTopicShareSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::EnableTopicShareRequest>
                    for EnableTopicShareSvc<T> {
                        type Response = super::EnableTopicShareResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::EnableTopicShareRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::enable_topic_share(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = EnableTopicShareSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DisableTopicShare" => {
                    #[allow(non_camel_case_types)]
                    struct DisableTopicShareSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DisableTopicShareRequest>
                    for DisableTopicShareSvc<T> {
                        type Response = super::DisableTopicShareResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DisableTopicShareRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::disable_topic_share(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DisableTopicShareSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicShare" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicShareSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicShareRequest>
                    for GetTopicShareSvc<T> {
                        type Response = super::GetTopicShareResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicShareRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_share(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicShareSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/UpdateTopicShareVisibility" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateTopicShareVisibilitySvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::UpdateTopicShareVisibilityRequest,
                    > for UpdateTopicShareVisibilitySvc<T> {
                        type Response = super::UpdateTopicShareVisibilityResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpdateTopicShareVisibilityRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::update_topic_share_visibility(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateTopicShareVisibilitySvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicShareAccess" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicShareAccessSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicShareAccessRequest>
                    for GetTopicShareAccessSvc<T> {
                        type Response = super::GetTopicShareAccessResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicShareAccessRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_share_access(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicShareAccessSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/RecordTopicShareView" => {
                    #[allow(non_camel_case_types)]
                    struct RecordTopicShareViewSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::RecordTopicShareViewRequest>
                    for RecordTopicShareViewSvc<T> {
                        type Response = super::RecordTopicShareViewResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RecordTopicShareViewRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::record_topic_share_view(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RecordTopicShareViewSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicComment" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicCommentSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicCommentRequest>
                    for GetTopicCommentSvc<T> {
                        type Response = super::GetTopicCommentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicCommentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_comment(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicCommentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ListTopicCommentThreads" => {
                    #[allow(non_camel_case_types)]
                    struct ListTopicCommentThreadsSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ListTopicCommentThreadsRequest>
                    for ListTopicCommentThreadsSvc<T> {
                        type Response = super::ListTopicCommentThreadsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListTopicCommentThreadsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::list_topic_comment_threads(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListTopicCommentThreadsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ListTopicCommentReplies" => {
                    #[allow(non_camel_case_types)]
                    struct ListTopicCommentRepliesSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ListTopicCommentRepliesRequest>
                    for ListTopicCommentRepliesSvc<T> {
                        type Response = super::ListTopicCommentRepliesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListTopicCommentRepliesRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::list_topic_comment_replies(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListTopicCommentRepliesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/CreateTopicComment" => {
                    #[allow(non_camel_case_types)]
                    struct CreateTopicCommentSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::CreateTopicCommentRequest>
                    for CreateTopicCommentSvc<T> {
                        type Response = super::CreateTopicCommentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateTopicCommentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::create_topic_comment(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateTopicCommentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/UpdateTopicComment" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateTopicCommentSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::UpdateTopicCommentRequest>
                    for UpdateTopicCommentSvc<T> {
                        type Response = super::UpdateTopicCommentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateTopicCommentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::update_topic_comment(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateTopicCommentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DeleteTopicComment" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteTopicCommentSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::DeleteTopicCommentRequest>
                    for DeleteTopicCommentSvc<T> {
                        type Response = super::DeleteTopicCommentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteTopicCommentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::delete_topic_comment(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteTopicCommentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/RestoreTopicComment" => {
                    #[allow(non_camel_case_types)]
                    struct RestoreTopicCommentSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::RestoreTopicCommentRequest>
                    for RestoreTopicCommentSvc<T> {
                        type Response = super::RestoreTopicCommentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RestoreTopicCommentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::restore_topic_comment(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RestoreTopicCommentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicCommentSummary" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicCommentSummarySvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicCommentSummaryRequest>
                    for GetTopicCommentSummarySvc<T> {
                        type Response = super::GetTopicCommentSummaryResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicCommentSummaryRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_comment_summary(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicCommentSummarySvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/AssociateTopicDocument" => {
                    #[allow(non_camel_case_types)]
                    struct AssociateTopicDocumentSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::AssociateTopicDocumentRequest>
                    for AssociateTopicDocumentSvc<T> {
                        type Response = super::AssociateTopicDocumentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::AssociateTopicDocumentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::associate_topic_document(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AssociateTopicDocumentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/DisassociateTopicDocument" => {
                    #[allow(non_camel_case_types)]
                    struct DisassociateTopicDocumentSvc<T: ConversationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<
                        super::DisassociateTopicDocumentRequest,
                    > for DisassociateTopicDocumentSvc<T> {
                        type Response = super::DisassociateTopicDocumentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::DisassociateTopicDocumentRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::disassociate_topic_document(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DisassociateTopicDocumentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/GetTopicDocument" => {
                    #[allow(non_camel_case_types)]
                    struct GetTopicDocumentSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::GetTopicDocumentRequest>
                    for GetTopicDocumentSvc<T> {
                        type Response = super::GetTopicDocumentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetTopicDocumentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::get_topic_document(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetTopicDocumentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ListTopicDocuments" => {
                    #[allow(non_camel_case_types)]
                    struct ListTopicDocumentsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ListTopicDocumentsRequest>
                    for ListTopicDocumentsSvc<T> {
                        type Response = super::ListTopicDocumentsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListTopicDocumentsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::list_topic_documents(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListTopicDocumentsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ConversationService/ListDocumentTopics" => {
                    #[allow(non_camel_case_types)]
                    struct ListDocumentTopicsSvc<T: ConversationService>(pub Arc<T>);
                    impl<
                        T: ConversationService,
                    > tonic::server::UnaryService<super::ListDocumentTopicsRequest>
                    for ListDocumentTopicsSvc<T> {
                        type Response = super::ListDocumentTopicsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListDocumentTopicsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConversationService>::list_document_topics(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListDocumentTopicsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for ConversationServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.ConversationService";
    impl<T> tonic::server::NamedService for ConversationServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod trash_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct TrashServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl TrashServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> TrashServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> TrashServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            TrashServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn list_trash_items(
            &mut self,
            request: impl tonic::IntoRequest<super::ListTrashItemsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTrashItemsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.TrashService/ListTrashItems",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.TrashService",
                        "ListTrashItems",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn count_trash_by_type(
            &mut self,
            request: impl tonic::IntoRequest<super::CountTrashByTypeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CountTrashByTypeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.TrashService/CountTrashByType",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.TrashService",
                        "CountTrashByType",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn restore_trash_items(
            &mut self,
            request: impl tonic::IntoRequest<super::RestoreTrashItemsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreTrashItemsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.TrashService/RestoreTrashItems",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.TrashService",
                        "RestoreTrashItems",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn purge_trash_items(
            &mut self,
            request: impl tonic::IntoRequest<super::PurgeTrashItemsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PurgeTrashItemsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.TrashService/PurgeTrashItems",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.TrashService",
                        "PurgeTrashItems",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn empty_trash(
            &mut self,
            request: impl tonic::IntoRequest<super::EmptyTrashRequest>,
        ) -> std::result::Result<
            tonic::Response<super::EmptyTrashResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.TrashService/EmptyTrash",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new("lobehub.v1.conversation.TrashService", "EmptyTrash"),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn trash_resources(
            &mut self,
            request: impl tonic::IntoRequest<super::TrashResourcesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::TrashResourcesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.TrashService/TrashResources",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.TrashService",
                        "TrashResources",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod trash_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with TrashServiceServer.
    #[async_trait]
    pub trait TrashService: std::marker::Send + std::marker::Sync + 'static {
        async fn list_trash_items(
            &self,
            request: tonic::Request<super::ListTrashItemsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTrashItemsResponse>,
            tonic::Status,
        >;
        async fn count_trash_by_type(
            &self,
            request: tonic::Request<super::CountTrashByTypeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CountTrashByTypeResponse>,
            tonic::Status,
        >;
        async fn restore_trash_items(
            &self,
            request: tonic::Request<super::RestoreTrashItemsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreTrashItemsResponse>,
            tonic::Status,
        >;
        async fn purge_trash_items(
            &self,
            request: tonic::Request<super::PurgeTrashItemsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PurgeTrashItemsResponse>,
            tonic::Status,
        >;
        async fn empty_trash(
            &self,
            request: tonic::Request<super::EmptyTrashRequest>,
        ) -> std::result::Result<
            tonic::Response<super::EmptyTrashResponse>,
            tonic::Status,
        >;
        async fn trash_resources(
            &self,
            request: tonic::Request<super::TrashResourcesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::TrashResourcesResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct TrashServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> TrashServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>> for TrashServiceServer<T>
    where
        T: TrashService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.TrashService/ListTrashItems" => {
                    #[allow(non_camel_case_types)]
                    struct ListTrashItemsSvc<T: TrashService>(pub Arc<T>);
                    impl<
                        T: TrashService,
                    > tonic::server::UnaryService<super::ListTrashItemsRequest>
                    for ListTrashItemsSvc<T> {
                        type Response = super::ListTrashItemsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListTrashItemsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as TrashService>::list_trash_items(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListTrashItemsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.TrashService/CountTrashByType" => {
                    #[allow(non_camel_case_types)]
                    struct CountTrashByTypeSvc<T: TrashService>(pub Arc<T>);
                    impl<
                        T: TrashService,
                    > tonic::server::UnaryService<super::CountTrashByTypeRequest>
                    for CountTrashByTypeSvc<T> {
                        type Response = super::CountTrashByTypeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CountTrashByTypeRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as TrashService>::count_trash_by_type(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CountTrashByTypeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.TrashService/RestoreTrashItems" => {
                    #[allow(non_camel_case_types)]
                    struct RestoreTrashItemsSvc<T: TrashService>(pub Arc<T>);
                    impl<
                        T: TrashService,
                    > tonic::server::UnaryService<super::RestoreTrashItemsRequest>
                    for RestoreTrashItemsSvc<T> {
                        type Response = super::RestoreTrashItemsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RestoreTrashItemsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as TrashService>::restore_trash_items(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RestoreTrashItemsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.TrashService/PurgeTrashItems" => {
                    #[allow(non_camel_case_types)]
                    struct PurgeTrashItemsSvc<T: TrashService>(pub Arc<T>);
                    impl<
                        T: TrashService,
                    > tonic::server::UnaryService<super::PurgeTrashItemsRequest>
                    for PurgeTrashItemsSvc<T> {
                        type Response = super::PurgeTrashItemsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::PurgeTrashItemsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as TrashService>::purge_trash_items(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = PurgeTrashItemsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.TrashService/EmptyTrash" => {
                    #[allow(non_camel_case_types)]
                    struct EmptyTrashSvc<T: TrashService>(pub Arc<T>);
                    impl<
                        T: TrashService,
                    > tonic::server::UnaryService<super::EmptyTrashRequest>
                    for EmptyTrashSvc<T> {
                        type Response = super::EmptyTrashResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::EmptyTrashRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as TrashService>::empty_trash(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = EmptyTrashSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.TrashService/TrashResources" => {
                    #[allow(non_camel_case_types)]
                    struct TrashResourcesSvc<T: TrashService>(pub Arc<T>);
                    impl<
                        T: TrashService,
                    > tonic::server::UnaryService<super::TrashResourcesRequest>
                    for TrashResourcesSvc<T> {
                        type Response = super::TrashResourcesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::TrashResourcesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as TrashService>::trash_resources(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = TrashResourcesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for TrashServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.TrashService";
    impl<T> tonic::server::NamedService for TrashServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod channel_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct ChannelServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ChannelServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> ChannelServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> ChannelServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            ChannelServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn create_channel(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/CreateChannel",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "CreateChannel",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/GetChannel",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "GetChannel",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channels(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/ListChannels",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "ListChannels",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_channel(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/UpdateChannel",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "UpdateChannel",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_channel(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/DeleteChannel",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "DeleteChannel",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn restore_channel(
            &mut self,
            request: impl tonic::IntoRequest<super::RestoreChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreChannelResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/RestoreChannel",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "RestoreChannel",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn purge_channel(
            &mut self,
            request: impl tonic::IntoRequest<super::PurgeChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PurgeChannelResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/PurgeChannel",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "PurgeChannel",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn add_channel_member(
            &mut self,
            request: impl tonic::IntoRequest<super::AddChannelMemberRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AddChannelMemberResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/AddChannelMember",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "AddChannelMember",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel_member(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelMemberRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelMemberResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/GetChannelMember",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "GetChannelMember",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_members(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelMembersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMembersResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/ListChannelMembers",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "ListChannelMembers",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_channel_member(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateChannelMemberRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelMemberResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/UpdateChannelMember",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "UpdateChannelMember",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn remove_channel_member(
            &mut self,
            request: impl tonic::IntoRequest<super::RemoveChannelMemberRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveChannelMemberResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/RemoveChannelMember",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "RemoveChannelMember",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_channel_message(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/CreateChannelMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "CreateChannelMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel_message(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/GetChannelMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "GetChannelMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/ListChannelMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "ListChannelMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_channel_message(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/UpdateChannelMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "UpdateChannelMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_channel_message(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/DeleteChannelMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "DeleteChannelMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_channel_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateChannelThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/CreateChannelThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "CreateChannelThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/GetChannelThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "GetChannelThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_threads(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelThreadsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelThreadsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/ListChannelThreads",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "ListChannelThreads",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_channel_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateChannelThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/UpdateChannelThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "UpdateChannelThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_channel_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteChannelThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/DeleteChannelThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "DeleteChannelThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn add_channel_message_reaction(
            &mut self,
            request: impl tonic::IntoRequest<super::AddChannelMessageReactionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AddChannelMessageReactionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/AddChannelMessageReaction",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "AddChannelMessageReaction",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn remove_channel_message_reaction(
            &mut self,
            request: impl tonic::IntoRequest<super::RemoveChannelMessageReactionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveChannelMessageReactionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/RemoveChannelMessageReaction",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "RemoveChannelMessageReaction",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_message_reactions(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelMessageReactionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessageReactionsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/ListChannelMessageReactions",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "ListChannelMessageReactions",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn pin_channel_message(
            &mut self,
            request: impl tonic::IntoRequest<super::PinChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PinChannelMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/PinChannelMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "PinChannelMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn unpin_channel_message(
            &mut self,
            request: impl tonic::IntoRequest<super::UnpinChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnpinChannelMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/UnpinChannelMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "UnpinChannelMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_message_pins(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelMessagePinsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessagePinsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/ListChannelMessagePins",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "ListChannelMessagePins",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn favorite_channel_message(
            &mut self,
            request: impl tonic::IntoRequest<super::FavoriteChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::FavoriteChannelMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/FavoriteChannelMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "FavoriteChannelMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_channel_message_favorite(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteChannelMessageFavoriteRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelMessageFavoriteResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/DeleteChannelMessageFavorite",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "DeleteChannelMessageFavorite",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_message_favorites(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelMessageFavoritesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessageFavoritesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelService/ListChannelMessageFavorites",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelService",
                        "ListChannelMessageFavorites",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod channel_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ChannelServiceServer.
    #[async_trait]
    pub trait ChannelService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_channel(
            &self,
            request: tonic::Request<super::CreateChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelResponse>,
            tonic::Status,
        >;
        async fn get_channel(
            &self,
            request: tonic::Request<super::GetChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelResponse>,
            tonic::Status,
        >;
        async fn list_channels(
            &self,
            request: tonic::Request<super::ListChannelsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelsResponse>,
            tonic::Status,
        >;
        async fn update_channel(
            &self,
            request: tonic::Request<super::UpdateChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelResponse>,
            tonic::Status,
        >;
        async fn delete_channel(
            &self,
            request: tonic::Request<super::DeleteChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelResponse>,
            tonic::Status,
        >;
        async fn restore_channel(
            &self,
            request: tonic::Request<super::RestoreChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RestoreChannelResponse>,
            tonic::Status,
        >;
        async fn purge_channel(
            &self,
            request: tonic::Request<super::PurgeChannelRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PurgeChannelResponse>,
            tonic::Status,
        >;
        async fn add_channel_member(
            &self,
            request: tonic::Request<super::AddChannelMemberRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AddChannelMemberResponse>,
            tonic::Status,
        >;
        async fn get_channel_member(
            &self,
            request: tonic::Request<super::GetChannelMemberRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelMemberResponse>,
            tonic::Status,
        >;
        async fn list_channel_members(
            &self,
            request: tonic::Request<super::ListChannelMembersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMembersResponse>,
            tonic::Status,
        >;
        async fn update_channel_member(
            &self,
            request: tonic::Request<super::UpdateChannelMemberRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelMemberResponse>,
            tonic::Status,
        >;
        async fn remove_channel_member(
            &self,
            request: tonic::Request<super::RemoveChannelMemberRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveChannelMemberResponse>,
            tonic::Status,
        >;
        async fn create_channel_message(
            &self,
            request: tonic::Request<super::CreateChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelMessageResponse>,
            tonic::Status,
        >;
        async fn get_channel_message(
            &self,
            request: tonic::Request<super::GetChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelMessageResponse>,
            tonic::Status,
        >;
        async fn list_channel_messages(
            &self,
            request: tonic::Request<super::ListChannelMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessagesResponse>,
            tonic::Status,
        >;
        async fn update_channel_message(
            &self,
            request: tonic::Request<super::UpdateChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelMessageResponse>,
            tonic::Status,
        >;
        async fn delete_channel_message(
            &self,
            request: tonic::Request<super::DeleteChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelMessageResponse>,
            tonic::Status,
        >;
        async fn create_channel_thread(
            &self,
            request: tonic::Request<super::CreateChannelThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelThreadResponse>,
            tonic::Status,
        >;
        async fn get_channel_thread(
            &self,
            request: tonic::Request<super::GetChannelThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelThreadResponse>,
            tonic::Status,
        >;
        async fn list_channel_threads(
            &self,
            request: tonic::Request<super::ListChannelThreadsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelThreadsResponse>,
            tonic::Status,
        >;
        async fn update_channel_thread(
            &self,
            request: tonic::Request<super::UpdateChannelThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelThreadResponse>,
            tonic::Status,
        >;
        async fn delete_channel_thread(
            &self,
            request: tonic::Request<super::DeleteChannelThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelThreadResponse>,
            tonic::Status,
        >;
        async fn add_channel_message_reaction(
            &self,
            request: tonic::Request<super::AddChannelMessageReactionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AddChannelMessageReactionResponse>,
            tonic::Status,
        >;
        async fn remove_channel_message_reaction(
            &self,
            request: tonic::Request<super::RemoveChannelMessageReactionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveChannelMessageReactionResponse>,
            tonic::Status,
        >;
        async fn list_channel_message_reactions(
            &self,
            request: tonic::Request<super::ListChannelMessageReactionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessageReactionsResponse>,
            tonic::Status,
        >;
        async fn pin_channel_message(
            &self,
            request: tonic::Request<super::PinChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PinChannelMessageResponse>,
            tonic::Status,
        >;
        async fn unpin_channel_message(
            &self,
            request: tonic::Request<super::UnpinChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnpinChannelMessageResponse>,
            tonic::Status,
        >;
        async fn list_channel_message_pins(
            &self,
            request: tonic::Request<super::ListChannelMessagePinsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessagePinsResponse>,
            tonic::Status,
        >;
        async fn favorite_channel_message(
            &self,
            request: tonic::Request<super::FavoriteChannelMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::FavoriteChannelMessageResponse>,
            tonic::Status,
        >;
        async fn delete_channel_message_favorite(
            &self,
            request: tonic::Request<super::DeleteChannelMessageFavoriteRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelMessageFavoriteResponse>,
            tonic::Status,
        >;
        async fn list_channel_message_favorites(
            &self,
            request: tonic::Request<super::ListChannelMessageFavoritesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessageFavoritesResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ChannelServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ChannelServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>> for ChannelServiceServer<T>
    where
        T: ChannelService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.ChannelService/CreateChannel" => {
                    #[allow(non_camel_case_types)]
                    struct CreateChannelSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::CreateChannelRequest>
                    for CreateChannelSvc<T> {
                        type Response = super::CreateChannelResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateChannelRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::create_channel(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateChannelSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/GetChannel" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::GetChannelRequest>
                    for GetChannelSvc<T> {
                        type Response = super::GetChannelResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetChannelRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::get_channel(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/ListChannels" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelsSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::ListChannelsRequest>
                    for ListChannelsSvc<T> {
                        type Response = super::ListChannelsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::list_channels(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/UpdateChannel" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateChannelSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::UpdateChannelRequest>
                    for UpdateChannelSvc<T> {
                        type Response = super::UpdateChannelResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateChannelRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::update_channel(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateChannelSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/DeleteChannel" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteChannelSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::DeleteChannelRequest>
                    for DeleteChannelSvc<T> {
                        type Response = super::DeleteChannelResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteChannelRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::delete_channel(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteChannelSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/RestoreChannel" => {
                    #[allow(non_camel_case_types)]
                    struct RestoreChannelSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::RestoreChannelRequest>
                    for RestoreChannelSvc<T> {
                        type Response = super::RestoreChannelResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RestoreChannelRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::restore_channel(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RestoreChannelSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/PurgeChannel" => {
                    #[allow(non_camel_case_types)]
                    struct PurgeChannelSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::PurgeChannelRequest>
                    for PurgeChannelSvc<T> {
                        type Response = super::PurgeChannelResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::PurgeChannelRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::purge_channel(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = PurgeChannelSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/AddChannelMember" => {
                    #[allow(non_camel_case_types)]
                    struct AddChannelMemberSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::AddChannelMemberRequest>
                    for AddChannelMemberSvc<T> {
                        type Response = super::AddChannelMemberResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::AddChannelMemberRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::add_channel_member(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AddChannelMemberSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/GetChannelMember" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelMemberSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::GetChannelMemberRequest>
                    for GetChannelMemberSvc<T> {
                        type Response = super::GetChannelMemberResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetChannelMemberRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::get_channel_member(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelMemberSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/ListChannelMembers" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelMembersSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::ListChannelMembersRequest>
                    for ListChannelMembersSvc<T> {
                        type Response = super::ListChannelMembersResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelMembersRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::list_channel_members(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelMembersSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/UpdateChannelMember" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateChannelMemberSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::UpdateChannelMemberRequest>
                    for UpdateChannelMemberSvc<T> {
                        type Response = super::UpdateChannelMemberResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateChannelMemberRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::update_channel_member(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateChannelMemberSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/RemoveChannelMember" => {
                    #[allow(non_camel_case_types)]
                    struct RemoveChannelMemberSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::RemoveChannelMemberRequest>
                    for RemoveChannelMemberSvc<T> {
                        type Response = super::RemoveChannelMemberResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RemoveChannelMemberRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::remove_channel_member(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RemoveChannelMemberSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/CreateChannelMessage" => {
                    #[allow(non_camel_case_types)]
                    struct CreateChannelMessageSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::CreateChannelMessageRequest>
                    for CreateChannelMessageSvc<T> {
                        type Response = super::CreateChannelMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateChannelMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::create_channel_message(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateChannelMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/GetChannelMessage" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelMessageSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::GetChannelMessageRequest>
                    for GetChannelMessageSvc<T> {
                        type Response = super::GetChannelMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetChannelMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::get_channel_message(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/ListChannelMessages" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelMessagesSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::ListChannelMessagesRequest>
                    for ListChannelMessagesSvc<T> {
                        type Response = super::ListChannelMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::list_channel_messages(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/UpdateChannelMessage" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateChannelMessageSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::UpdateChannelMessageRequest>
                    for UpdateChannelMessageSvc<T> {
                        type Response = super::UpdateChannelMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateChannelMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::update_channel_message(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateChannelMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/DeleteChannelMessage" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteChannelMessageSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::DeleteChannelMessageRequest>
                    for DeleteChannelMessageSvc<T> {
                        type Response = super::DeleteChannelMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteChannelMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::delete_channel_message(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteChannelMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/CreateChannelThread" => {
                    #[allow(non_camel_case_types)]
                    struct CreateChannelThreadSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::CreateChannelThreadRequest>
                    for CreateChannelThreadSvc<T> {
                        type Response = super::CreateChannelThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateChannelThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::create_channel_thread(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateChannelThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/GetChannelThread" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelThreadSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::GetChannelThreadRequest>
                    for GetChannelThreadSvc<T> {
                        type Response = super::GetChannelThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetChannelThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::get_channel_thread(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/ListChannelThreads" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelThreadsSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::ListChannelThreadsRequest>
                    for ListChannelThreadsSvc<T> {
                        type Response = super::ListChannelThreadsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelThreadsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::list_channel_threads(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelThreadsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/UpdateChannelThread" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateChannelThreadSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::UpdateChannelThreadRequest>
                    for UpdateChannelThreadSvc<T> {
                        type Response = super::UpdateChannelThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateChannelThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::update_channel_thread(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateChannelThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/DeleteChannelThread" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteChannelThreadSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::DeleteChannelThreadRequest>
                    for DeleteChannelThreadSvc<T> {
                        type Response = super::DeleteChannelThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteChannelThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::delete_channel_thread(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteChannelThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/AddChannelMessageReaction" => {
                    #[allow(non_camel_case_types)]
                    struct AddChannelMessageReactionSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<
                        super::AddChannelMessageReactionRequest,
                    > for AddChannelMessageReactionSvc<T> {
                        type Response = super::AddChannelMessageReactionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::AddChannelMessageReactionRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::add_channel_message_reaction(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AddChannelMessageReactionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/RemoveChannelMessageReaction" => {
                    #[allow(non_camel_case_types)]
                    struct RemoveChannelMessageReactionSvc<T: ChannelService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<
                        super::RemoveChannelMessageReactionRequest,
                    > for RemoveChannelMessageReactionSvc<T> {
                        type Response = super::RemoveChannelMessageReactionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RemoveChannelMessageReactionRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::remove_channel_message_reaction(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RemoveChannelMessageReactionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/ListChannelMessageReactions" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelMessageReactionsSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<
                        super::ListChannelMessageReactionsRequest,
                    > for ListChannelMessageReactionsSvc<T> {
                        type Response = super::ListChannelMessageReactionsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListChannelMessageReactionsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::list_channel_message_reactions(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelMessageReactionsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/PinChannelMessage" => {
                    #[allow(non_camel_case_types)]
                    struct PinChannelMessageSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::PinChannelMessageRequest>
                    for PinChannelMessageSvc<T> {
                        type Response = super::PinChannelMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::PinChannelMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::pin_channel_message(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = PinChannelMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/UnpinChannelMessage" => {
                    #[allow(non_camel_case_types)]
                    struct UnpinChannelMessageSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::UnpinChannelMessageRequest>
                    for UnpinChannelMessageSvc<T> {
                        type Response = super::UnpinChannelMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UnpinChannelMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::unpin_channel_message(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UnpinChannelMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/ListChannelMessagePins" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelMessagePinsSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::ListChannelMessagePinsRequest>
                    for ListChannelMessagePinsSvc<T> {
                        type Response = super::ListChannelMessagePinsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelMessagePinsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::list_channel_message_pins(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelMessagePinsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/FavoriteChannelMessage" => {
                    #[allow(non_camel_case_types)]
                    struct FavoriteChannelMessageSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<super::FavoriteChannelMessageRequest>
                    for FavoriteChannelMessageSvc<T> {
                        type Response = super::FavoriteChannelMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::FavoriteChannelMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::favorite_channel_message(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = FavoriteChannelMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/DeleteChannelMessageFavorite" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteChannelMessageFavoriteSvc<T: ChannelService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<
                        super::DeleteChannelMessageFavoriteRequest,
                    > for DeleteChannelMessageFavoriteSvc<T> {
                        type Response = super::DeleteChannelMessageFavoriteResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::DeleteChannelMessageFavoriteRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::delete_channel_message_favorite(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteChannelMessageFavoriteSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelService/ListChannelMessageFavorites" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelMessageFavoritesSvc<T: ChannelService>(pub Arc<T>);
                    impl<
                        T: ChannelService,
                    > tonic::server::UnaryService<
                        super::ListChannelMessageFavoritesRequest,
                    > for ListChannelMessageFavoritesSvc<T> {
                        type Response = super::ListChannelMessageFavoritesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListChannelMessageFavoritesRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelService>::list_channel_message_favorites(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelMessageFavoritesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for ChannelServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.ChannelService";
    impl<T> tonic::server::NamedService for ChannelServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod channel_ops_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct ChannelOpsServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ChannelOpsServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> ChannelOpsServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> ChannelOpsServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            ChannelOpsServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn create_channel_section(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateChannelSectionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelSectionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelSection",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "CreateChannelSection",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel_section(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelSectionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelSectionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelSection",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "GetChannelSection",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_sections(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelSectionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelSectionsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelSections",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ListChannelSections",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_channel_section(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateChannelSectionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelSectionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/UpdateChannelSection",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "UpdateChannelSection",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_channel_section(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteChannelSectionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelSectionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/DeleteChannelSection",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "DeleteChannelSection",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn reorder_channel_sections(
            &mut self,
            request: impl tonic::IntoRequest<super::ReorderChannelSectionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReorderChannelSectionsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ReorderChannelSections",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ReorderChannelSections",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn attach_channel_message_file(
            &mut self,
            request: impl tonic::IntoRequest<super::AttachChannelMessageFileRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AttachChannelMessageFileResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/AttachChannelMessageFile",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "AttachChannelMessageFile",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn detach_channel_message_file(
            &mut self,
            request: impl tonic::IntoRequest<super::DetachChannelMessageFileRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DetachChannelMessageFileResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/DetachChannelMessageFile",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "DetachChannelMessageFile",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_message_files(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelMessageFilesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessageFilesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelMessageFiles",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ListChannelMessageFiles",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_channel_member_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateChannelMemberGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelMemberGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelMemberGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "CreateChannelMemberGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel_member_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelMemberGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelMemberGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelMemberGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "GetChannelMemberGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_member_grants(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelMemberGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMemberGrantsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelMemberGrants",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ListChannelMemberGrants",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn decide_channel_member_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::DecideChannelMemberGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DecideChannelMemberGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/DecideChannelMemberGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "DecideChannelMemberGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn revoke_channel_member_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::RevokeChannelMemberGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeChannelMemberGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/RevokeChannelMemberGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "RevokeChannelMemberGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_channel_agent_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateChannelAgentGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelAgentGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelAgentGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "CreateChannelAgentGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel_agent_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelAgentGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelAgentGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelAgentGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "GetChannelAgentGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_agent_grants(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelAgentGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelAgentGrantsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelAgentGrants",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ListChannelAgentGrants",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn decide_channel_agent_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::DecideChannelAgentGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DecideChannelAgentGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/DecideChannelAgentGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "DecideChannelAgentGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn revoke_channel_agent_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::RevokeChannelAgentGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeChannelAgentGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/RevokeChannelAgentGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "RevokeChannelAgentGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_channel_credential_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateChannelCredentialGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelCredentialGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelCredentialGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "CreateChannelCredentialGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel_credential_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelCredentialGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelCredentialGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelCredentialGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "GetChannelCredentialGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_credential_grants(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelCredentialGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelCredentialGrantsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelCredentialGrants",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ListChannelCredentialGrants",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn revoke_channel_credential_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::RevokeChannelCredentialGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeChannelCredentialGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/RevokeChannelCredentialGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "RevokeChannelCredentialGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn resolve_channel_credential_grant(
            &mut self,
            request: impl tonic::IntoRequest<super::ResolveChannelCredentialGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveChannelCredentialGrantResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ResolveChannelCredentialGrant",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ResolveChannelCredentialGrant",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_channel_job(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateChannelJobRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelJobResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelJob",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "CreateChannelJob",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_channel_job(
            &mut self,
            request: impl tonic::IntoRequest<super::GetChannelJobRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelJobResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelJob",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "GetChannelJob",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_jobs(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelJobsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelJobsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelJobs",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ListChannelJobs",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_channel_job_status(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateChannelJobStatusRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelJobStatusResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/UpdateChannelJobStatus",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "UpdateChannelJobStatus",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn cancel_channel_job(
            &mut self,
            request: impl tonic::IntoRequest<super::CancelChannelJobRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CancelChannelJobResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/CancelChannelJob",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "CancelChannelJob",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn append_channel_audit(
            &mut self,
            request: impl tonic::IntoRequest<super::AppendChannelAuditRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AppendChannelAuditResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/AppendChannelAudit",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "AppendChannelAudit",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_channel_audit(
            &mut self,
            request: impl tonic::IntoRequest<super::ListChannelAuditRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelAuditResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelAudit",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ChannelOpsService",
                        "ListChannelAudit",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod channel_ops_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ChannelOpsServiceServer.
    #[async_trait]
    pub trait ChannelOpsService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_channel_section(
            &self,
            request: tonic::Request<super::CreateChannelSectionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelSectionResponse>,
            tonic::Status,
        >;
        async fn get_channel_section(
            &self,
            request: tonic::Request<super::GetChannelSectionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelSectionResponse>,
            tonic::Status,
        >;
        async fn list_channel_sections(
            &self,
            request: tonic::Request<super::ListChannelSectionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelSectionsResponse>,
            tonic::Status,
        >;
        async fn update_channel_section(
            &self,
            request: tonic::Request<super::UpdateChannelSectionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelSectionResponse>,
            tonic::Status,
        >;
        async fn delete_channel_section(
            &self,
            request: tonic::Request<super::DeleteChannelSectionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteChannelSectionResponse>,
            tonic::Status,
        >;
        async fn reorder_channel_sections(
            &self,
            request: tonic::Request<super::ReorderChannelSectionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReorderChannelSectionsResponse>,
            tonic::Status,
        >;
        async fn attach_channel_message_file(
            &self,
            request: tonic::Request<super::AttachChannelMessageFileRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AttachChannelMessageFileResponse>,
            tonic::Status,
        >;
        async fn detach_channel_message_file(
            &self,
            request: tonic::Request<super::DetachChannelMessageFileRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DetachChannelMessageFileResponse>,
            tonic::Status,
        >;
        async fn list_channel_message_files(
            &self,
            request: tonic::Request<super::ListChannelMessageFilesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMessageFilesResponse>,
            tonic::Status,
        >;
        async fn create_channel_member_grant(
            &self,
            request: tonic::Request<super::CreateChannelMemberGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelMemberGrantResponse>,
            tonic::Status,
        >;
        async fn get_channel_member_grant(
            &self,
            request: tonic::Request<super::GetChannelMemberGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelMemberGrantResponse>,
            tonic::Status,
        >;
        async fn list_channel_member_grants(
            &self,
            request: tonic::Request<super::ListChannelMemberGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelMemberGrantsResponse>,
            tonic::Status,
        >;
        async fn decide_channel_member_grant(
            &self,
            request: tonic::Request<super::DecideChannelMemberGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DecideChannelMemberGrantResponse>,
            tonic::Status,
        >;
        async fn revoke_channel_member_grant(
            &self,
            request: tonic::Request<super::RevokeChannelMemberGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeChannelMemberGrantResponse>,
            tonic::Status,
        >;
        async fn create_channel_agent_grant(
            &self,
            request: tonic::Request<super::CreateChannelAgentGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelAgentGrantResponse>,
            tonic::Status,
        >;
        async fn get_channel_agent_grant(
            &self,
            request: tonic::Request<super::GetChannelAgentGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelAgentGrantResponse>,
            tonic::Status,
        >;
        async fn list_channel_agent_grants(
            &self,
            request: tonic::Request<super::ListChannelAgentGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelAgentGrantsResponse>,
            tonic::Status,
        >;
        async fn decide_channel_agent_grant(
            &self,
            request: tonic::Request<super::DecideChannelAgentGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DecideChannelAgentGrantResponse>,
            tonic::Status,
        >;
        async fn revoke_channel_agent_grant(
            &self,
            request: tonic::Request<super::RevokeChannelAgentGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeChannelAgentGrantResponse>,
            tonic::Status,
        >;
        async fn create_channel_credential_grant(
            &self,
            request: tonic::Request<super::CreateChannelCredentialGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelCredentialGrantResponse>,
            tonic::Status,
        >;
        async fn get_channel_credential_grant(
            &self,
            request: tonic::Request<super::GetChannelCredentialGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelCredentialGrantResponse>,
            tonic::Status,
        >;
        async fn list_channel_credential_grants(
            &self,
            request: tonic::Request<super::ListChannelCredentialGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelCredentialGrantsResponse>,
            tonic::Status,
        >;
        async fn revoke_channel_credential_grant(
            &self,
            request: tonic::Request<super::RevokeChannelCredentialGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeChannelCredentialGrantResponse>,
            tonic::Status,
        >;
        async fn resolve_channel_credential_grant(
            &self,
            request: tonic::Request<super::ResolveChannelCredentialGrantRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveChannelCredentialGrantResponse>,
            tonic::Status,
        >;
        async fn create_channel_job(
            &self,
            request: tonic::Request<super::CreateChannelJobRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateChannelJobResponse>,
            tonic::Status,
        >;
        async fn get_channel_job(
            &self,
            request: tonic::Request<super::GetChannelJobRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetChannelJobResponse>,
            tonic::Status,
        >;
        async fn list_channel_jobs(
            &self,
            request: tonic::Request<super::ListChannelJobsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelJobsResponse>,
            tonic::Status,
        >;
        async fn update_channel_job_status(
            &self,
            request: tonic::Request<super::UpdateChannelJobStatusRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateChannelJobStatusResponse>,
            tonic::Status,
        >;
        async fn cancel_channel_job(
            &self,
            request: tonic::Request<super::CancelChannelJobRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CancelChannelJobResponse>,
            tonic::Status,
        >;
        async fn append_channel_audit(
            &self,
            request: tonic::Request<super::AppendChannelAuditRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AppendChannelAuditResponse>,
            tonic::Status,
        >;
        async fn list_channel_audit(
            &self,
            request: tonic::Request<super::ListChannelAuditRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListChannelAuditResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ChannelOpsServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ChannelOpsServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>> for ChannelOpsServiceServer<T>
    where
        T: ChannelOpsService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelSection" => {
                    #[allow(non_camel_case_types)]
                    struct CreateChannelSectionSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::CreateChannelSectionRequest>
                    for CreateChannelSectionSvc<T> {
                        type Response = super::CreateChannelSectionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateChannelSectionRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::create_channel_section(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateChannelSectionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelSection" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelSectionSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::GetChannelSectionRequest>
                    for GetChannelSectionSvc<T> {
                        type Response = super::GetChannelSectionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetChannelSectionRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::get_channel_section(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelSectionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelSections" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelSectionsSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::ListChannelSectionsRequest>
                    for ListChannelSectionsSvc<T> {
                        type Response = super::ListChannelSectionsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelSectionsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::list_channel_sections(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelSectionsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/UpdateChannelSection" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateChannelSectionSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::UpdateChannelSectionRequest>
                    for UpdateChannelSectionSvc<T> {
                        type Response = super::UpdateChannelSectionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateChannelSectionRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::update_channel_section(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateChannelSectionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/DeleteChannelSection" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteChannelSectionSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::DeleteChannelSectionRequest>
                    for DeleteChannelSectionSvc<T> {
                        type Response = super::DeleteChannelSectionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteChannelSectionRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::delete_channel_section(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteChannelSectionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ReorderChannelSections" => {
                    #[allow(non_camel_case_types)]
                    struct ReorderChannelSectionsSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::ReorderChannelSectionsRequest>
                    for ReorderChannelSectionsSvc<T> {
                        type Response = super::ReorderChannelSectionsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ReorderChannelSectionsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::reorder_channel_sections(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ReorderChannelSectionsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/AttachChannelMessageFile" => {
                    #[allow(non_camel_case_types)]
                    struct AttachChannelMessageFileSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::AttachChannelMessageFileRequest>
                    for AttachChannelMessageFileSvc<T> {
                        type Response = super::AttachChannelMessageFileResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::AttachChannelMessageFileRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::attach_channel_message_file(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AttachChannelMessageFileSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/DetachChannelMessageFile" => {
                    #[allow(non_camel_case_types)]
                    struct DetachChannelMessageFileSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::DetachChannelMessageFileRequest>
                    for DetachChannelMessageFileSvc<T> {
                        type Response = super::DetachChannelMessageFileResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::DetachChannelMessageFileRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::detach_channel_message_file(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DetachChannelMessageFileSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelMessageFiles" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelMessageFilesSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::ListChannelMessageFilesRequest>
                    for ListChannelMessageFilesSvc<T> {
                        type Response = super::ListChannelMessageFilesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListChannelMessageFilesRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::list_channel_message_files(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelMessageFilesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelMemberGrant" => {
                    #[allow(non_camel_case_types)]
                    struct CreateChannelMemberGrantSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::CreateChannelMemberGrantRequest>
                    for CreateChannelMemberGrantSvc<T> {
                        type Response = super::CreateChannelMemberGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::CreateChannelMemberGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::create_channel_member_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateChannelMemberGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelMemberGrant" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelMemberGrantSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::GetChannelMemberGrantRequest>
                    for GetChannelMemberGrantSvc<T> {
                        type Response = super::GetChannelMemberGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetChannelMemberGrantRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::get_channel_member_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelMemberGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelMemberGrants" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelMemberGrantsSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::ListChannelMemberGrantsRequest>
                    for ListChannelMemberGrantsSvc<T> {
                        type Response = super::ListChannelMemberGrantsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListChannelMemberGrantsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::list_channel_member_grants(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelMemberGrantsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/DecideChannelMemberGrant" => {
                    #[allow(non_camel_case_types)]
                    struct DecideChannelMemberGrantSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::DecideChannelMemberGrantRequest>
                    for DecideChannelMemberGrantSvc<T> {
                        type Response = super::DecideChannelMemberGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::DecideChannelMemberGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::decide_channel_member_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DecideChannelMemberGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/RevokeChannelMemberGrant" => {
                    #[allow(non_camel_case_types)]
                    struct RevokeChannelMemberGrantSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::RevokeChannelMemberGrantRequest>
                    for RevokeChannelMemberGrantSvc<T> {
                        type Response = super::RevokeChannelMemberGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RevokeChannelMemberGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::revoke_channel_member_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RevokeChannelMemberGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelAgentGrant" => {
                    #[allow(non_camel_case_types)]
                    struct CreateChannelAgentGrantSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::CreateChannelAgentGrantRequest>
                    for CreateChannelAgentGrantSvc<T> {
                        type Response = super::CreateChannelAgentGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::CreateChannelAgentGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::create_channel_agent_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateChannelAgentGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelAgentGrant" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelAgentGrantSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::GetChannelAgentGrantRequest>
                    for GetChannelAgentGrantSvc<T> {
                        type Response = super::GetChannelAgentGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetChannelAgentGrantRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::get_channel_agent_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelAgentGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelAgentGrants" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelAgentGrantsSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::ListChannelAgentGrantsRequest>
                    for ListChannelAgentGrantsSvc<T> {
                        type Response = super::ListChannelAgentGrantsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelAgentGrantsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::list_channel_agent_grants(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelAgentGrantsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/DecideChannelAgentGrant" => {
                    #[allow(non_camel_case_types)]
                    struct DecideChannelAgentGrantSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::DecideChannelAgentGrantRequest>
                    for DecideChannelAgentGrantSvc<T> {
                        type Response = super::DecideChannelAgentGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::DecideChannelAgentGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::decide_channel_agent_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DecideChannelAgentGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/RevokeChannelAgentGrant" => {
                    #[allow(non_camel_case_types)]
                    struct RevokeChannelAgentGrantSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::RevokeChannelAgentGrantRequest>
                    for RevokeChannelAgentGrantSvc<T> {
                        type Response = super::RevokeChannelAgentGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RevokeChannelAgentGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::revoke_channel_agent_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RevokeChannelAgentGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelCredentialGrant" => {
                    #[allow(non_camel_case_types)]
                    struct CreateChannelCredentialGrantSvc<T: ChannelOpsService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<
                        super::CreateChannelCredentialGrantRequest,
                    > for CreateChannelCredentialGrantSvc<T> {
                        type Response = super::CreateChannelCredentialGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::CreateChannelCredentialGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::create_channel_credential_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateChannelCredentialGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelCredentialGrant" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelCredentialGrantSvc<T: ChannelOpsService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<
                        super::GetChannelCredentialGrantRequest,
                    > for GetChannelCredentialGrantSvc<T> {
                        type Response = super::GetChannelCredentialGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::GetChannelCredentialGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::get_channel_credential_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelCredentialGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelCredentialGrants" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelCredentialGrantsSvc<T: ChannelOpsService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<
                        super::ListChannelCredentialGrantsRequest,
                    > for ListChannelCredentialGrantsSvc<T> {
                        type Response = super::ListChannelCredentialGrantsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListChannelCredentialGrantsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::list_channel_credential_grants(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelCredentialGrantsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/RevokeChannelCredentialGrant" => {
                    #[allow(non_camel_case_types)]
                    struct RevokeChannelCredentialGrantSvc<T: ChannelOpsService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<
                        super::RevokeChannelCredentialGrantRequest,
                    > for RevokeChannelCredentialGrantSvc<T> {
                        type Response = super::RevokeChannelCredentialGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RevokeChannelCredentialGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::revoke_channel_credential_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RevokeChannelCredentialGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ResolveChannelCredentialGrant" => {
                    #[allow(non_camel_case_types)]
                    struct ResolveChannelCredentialGrantSvc<T: ChannelOpsService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<
                        super::ResolveChannelCredentialGrantRequest,
                    > for ResolveChannelCredentialGrantSvc<T> {
                        type Response = super::ResolveChannelCredentialGrantResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ResolveChannelCredentialGrantRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::resolve_channel_credential_grant(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ResolveChannelCredentialGrantSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/CreateChannelJob" => {
                    #[allow(non_camel_case_types)]
                    struct CreateChannelJobSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::CreateChannelJobRequest>
                    for CreateChannelJobSvc<T> {
                        type Response = super::CreateChannelJobResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateChannelJobRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::create_channel_job(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateChannelJobSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/GetChannelJob" => {
                    #[allow(non_camel_case_types)]
                    struct GetChannelJobSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::GetChannelJobRequest>
                    for GetChannelJobSvc<T> {
                        type Response = super::GetChannelJobResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetChannelJobRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::get_channel_job(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetChannelJobSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelJobs" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelJobsSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::ListChannelJobsRequest>
                    for ListChannelJobsSvc<T> {
                        type Response = super::ListChannelJobsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelJobsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::list_channel_jobs(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelJobsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/UpdateChannelJobStatus" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateChannelJobStatusSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::UpdateChannelJobStatusRequest>
                    for UpdateChannelJobStatusSvc<T> {
                        type Response = super::UpdateChannelJobStatusResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateChannelJobStatusRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::update_channel_job_status(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateChannelJobStatusSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/CancelChannelJob" => {
                    #[allow(non_camel_case_types)]
                    struct CancelChannelJobSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::CancelChannelJobRequest>
                    for CancelChannelJobSvc<T> {
                        type Response = super::CancelChannelJobResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CancelChannelJobRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::cancel_channel_job(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CancelChannelJobSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/AppendChannelAudit" => {
                    #[allow(non_camel_case_types)]
                    struct AppendChannelAuditSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::AppendChannelAuditRequest>
                    for AppendChannelAuditSvc<T> {
                        type Response = super::AppendChannelAuditResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::AppendChannelAuditRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::append_channel_audit(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AppendChannelAuditSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ChannelOpsService/ListChannelAudit" => {
                    #[allow(non_camel_case_types)]
                    struct ListChannelAuditSvc<T: ChannelOpsService>(pub Arc<T>);
                    impl<
                        T: ChannelOpsService,
                    > tonic::server::UnaryService<super::ListChannelAuditRequest>
                    for ListChannelAuditSvc<T> {
                        type Response = super::ListChannelAuditResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListChannelAuditRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ChannelOpsService>::list_channel_audit(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListChannelAuditSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for ChannelOpsServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.ChannelOpsService";
    impl<T> tonic::server::NamedService for ChannelOpsServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod contact_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct ContactServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ContactServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> ContactServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> ContactServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            ContactServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn create_contact(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateContactResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/CreateContact",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "CreateContact",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_contact(
            &mut self,
            request: impl tonic::IntoRequest<super::GetContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/GetContact",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "GetContact",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_contacts(
            &mut self,
            request: impl tonic::IntoRequest<super::ListContactsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListContactsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/ListContacts",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "ListContacts",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_contact(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateContactResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/UpdateContact",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "UpdateContact",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_contact(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteContactResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/DeleteContact",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "DeleteContact",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_contact_scope_role(
            &mut self,
            request: impl tonic::IntoRequest<super::GetContactScopeRoleRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactScopeRoleResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/GetContactScopeRole",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "GetContactScopeRole",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_address_book(
            &mut self,
            request: impl tonic::IntoRequest<super::ListAddressBookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAddressBookResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/ListAddressBook",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "ListAddressBook",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn search_contacts(
            &mut self,
            request: impl tonic::IntoRequest<super::SearchContactsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SearchContactsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/SearchContacts",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "SearchContacts",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_contact_relation(
            &mut self,
            request: impl tonic::IntoRequest<super::GetContactRelationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactRelationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/GetContactRelation",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "GetContactRelation",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_people(
            &mut self,
            request: impl tonic::IntoRequest<super::ListPeopleRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListPeopleResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/ListPeople",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "ListPeople",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_contact_profile(
            &mut self,
            request: impl tonic::IntoRequest<super::GetContactProfileRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactProfileResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/GetContactProfile",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "GetContactProfile",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn resolve_agent_share(
            &mut self,
            request: impl tonic::IntoRequest<super::ResolveAgentShareRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveAgentShareResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/ResolveAgentShare",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "ResolveAgentShare",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_external_workspaces(
            &mut self,
            request: impl tonic::IntoRequest<super::ListExternalWorkspacesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListExternalWorkspacesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/ListExternalWorkspaces",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "ListExternalWorkspaces",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn open_to_external(
            &mut self,
            request: impl tonic::IntoRequest<super::OpenToExternalRequest>,
        ) -> std::result::Result<
            tonic::Response<super::OpenToExternalResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/OpenToExternal",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "OpenToExternal",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn remove_external(
            &mut self,
            request: impl tonic::IntoRequest<super::RemoveExternalRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveExternalResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactService/RemoveExternal",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactService",
                        "RemoveExternal",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod contact_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ContactServiceServer.
    #[async_trait]
    pub trait ContactService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_contact(
            &self,
            request: tonic::Request<super::CreateContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateContactResponse>,
            tonic::Status,
        >;
        async fn get_contact(
            &self,
            request: tonic::Request<super::GetContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactResponse>,
            tonic::Status,
        >;
        async fn list_contacts(
            &self,
            request: tonic::Request<super::ListContactsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListContactsResponse>,
            tonic::Status,
        >;
        async fn update_contact(
            &self,
            request: tonic::Request<super::UpdateContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateContactResponse>,
            tonic::Status,
        >;
        async fn delete_contact(
            &self,
            request: tonic::Request<super::DeleteContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteContactResponse>,
            tonic::Status,
        >;
        async fn get_contact_scope_role(
            &self,
            request: tonic::Request<super::GetContactScopeRoleRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactScopeRoleResponse>,
            tonic::Status,
        >;
        async fn list_address_book(
            &self,
            request: tonic::Request<super::ListAddressBookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAddressBookResponse>,
            tonic::Status,
        >;
        async fn search_contacts(
            &self,
            request: tonic::Request<super::SearchContactsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SearchContactsResponse>,
            tonic::Status,
        >;
        async fn get_contact_relation(
            &self,
            request: tonic::Request<super::GetContactRelationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactRelationResponse>,
            tonic::Status,
        >;
        async fn list_people(
            &self,
            request: tonic::Request<super::ListPeopleRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListPeopleResponse>,
            tonic::Status,
        >;
        async fn get_contact_profile(
            &self,
            request: tonic::Request<super::GetContactProfileRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactProfileResponse>,
            tonic::Status,
        >;
        async fn resolve_agent_share(
            &self,
            request: tonic::Request<super::ResolveAgentShareRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveAgentShareResponse>,
            tonic::Status,
        >;
        async fn list_external_workspaces(
            &self,
            request: tonic::Request<super::ListExternalWorkspacesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListExternalWorkspacesResponse>,
            tonic::Status,
        >;
        async fn open_to_external(
            &self,
            request: tonic::Request<super::OpenToExternalRequest>,
        ) -> std::result::Result<
            tonic::Response<super::OpenToExternalResponse>,
            tonic::Status,
        >;
        async fn remove_external(
            &self,
            request: tonic::Request<super::RemoveExternalRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveExternalResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ContactServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ContactServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>> for ContactServiceServer<T>
    where
        T: ContactService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.ContactService/CreateContact" => {
                    #[allow(non_camel_case_types)]
                    struct CreateContactSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::CreateContactRequest>
                    for CreateContactSvc<T> {
                        type Response = super::CreateContactResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateContactRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::create_contact(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateContactSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/GetContact" => {
                    #[allow(non_camel_case_types)]
                    struct GetContactSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::GetContactRequest>
                    for GetContactSvc<T> {
                        type Response = super::GetContactResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetContactRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::get_contact(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetContactSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/ListContacts" => {
                    #[allow(non_camel_case_types)]
                    struct ListContactsSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::ListContactsRequest>
                    for ListContactsSvc<T> {
                        type Response = super::ListContactsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListContactsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::list_contacts(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListContactsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/UpdateContact" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateContactSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::UpdateContactRequest>
                    for UpdateContactSvc<T> {
                        type Response = super::UpdateContactResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateContactRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::update_contact(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateContactSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/DeleteContact" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteContactSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::DeleteContactRequest>
                    for DeleteContactSvc<T> {
                        type Response = super::DeleteContactResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteContactRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::delete_contact(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteContactSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/GetContactScopeRole" => {
                    #[allow(non_camel_case_types)]
                    struct GetContactScopeRoleSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::GetContactScopeRoleRequest>
                    for GetContactScopeRoleSvc<T> {
                        type Response = super::GetContactScopeRoleResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetContactScopeRoleRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::get_contact_scope_role(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetContactScopeRoleSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/ListAddressBook" => {
                    #[allow(non_camel_case_types)]
                    struct ListAddressBookSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::ListAddressBookRequest>
                    for ListAddressBookSvc<T> {
                        type Response = super::ListAddressBookResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListAddressBookRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::list_address_book(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListAddressBookSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/SearchContacts" => {
                    #[allow(non_camel_case_types)]
                    struct SearchContactsSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::SearchContactsRequest>
                    for SearchContactsSvc<T> {
                        type Response = super::SearchContactsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SearchContactsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::search_contacts(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SearchContactsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/GetContactRelation" => {
                    #[allow(non_camel_case_types)]
                    struct GetContactRelationSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::GetContactRelationRequest>
                    for GetContactRelationSvc<T> {
                        type Response = super::GetContactRelationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetContactRelationRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::get_contact_relation(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetContactRelationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/ListPeople" => {
                    #[allow(non_camel_case_types)]
                    struct ListPeopleSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::ListPeopleRequest>
                    for ListPeopleSvc<T> {
                        type Response = super::ListPeopleResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListPeopleRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::list_people(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListPeopleSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/GetContactProfile" => {
                    #[allow(non_camel_case_types)]
                    struct GetContactProfileSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::GetContactProfileRequest>
                    for GetContactProfileSvc<T> {
                        type Response = super::GetContactProfileResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetContactProfileRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::get_contact_profile(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetContactProfileSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/ResolveAgentShare" => {
                    #[allow(non_camel_case_types)]
                    struct ResolveAgentShareSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::ResolveAgentShareRequest>
                    for ResolveAgentShareSvc<T> {
                        type Response = super::ResolveAgentShareResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ResolveAgentShareRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::resolve_agent_share(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ResolveAgentShareSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/ListExternalWorkspaces" => {
                    #[allow(non_camel_case_types)]
                    struct ListExternalWorkspacesSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::ListExternalWorkspacesRequest>
                    for ListExternalWorkspacesSvc<T> {
                        type Response = super::ListExternalWorkspacesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListExternalWorkspacesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::list_external_workspaces(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListExternalWorkspacesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/OpenToExternal" => {
                    #[allow(non_camel_case_types)]
                    struct OpenToExternalSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::OpenToExternalRequest>
                    for OpenToExternalSvc<T> {
                        type Response = super::OpenToExternalResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::OpenToExternalRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::open_to_external(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = OpenToExternalSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactService/RemoveExternal" => {
                    #[allow(non_camel_case_types)]
                    struct RemoveExternalSvc<T: ContactService>(pub Arc<T>);
                    impl<
                        T: ContactService,
                    > tonic::server::UnaryService<super::RemoveExternalRequest>
                    for RemoveExternalSvc<T> {
                        type Response = super::RemoveExternalResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RemoveExternalRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactService>::remove_external(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RemoveExternalSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for ContactServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.ContactService";
    impl<T> tonic::server::NamedService for ContactServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod contact_request_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct ContactRequestServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ContactRequestServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> ContactRequestServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> ContactRequestServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            ContactRequestServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn send_contact_request(
            &mut self,
            request: impl tonic::IntoRequest<super::SendContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SendContactRequestResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactRequestService/SendContactRequest",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactRequestService",
                        "SendContactRequest",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_contact_request(
            &mut self,
            request: impl tonic::IntoRequest<super::GetContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactRequestResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactRequestService/GetContactRequest",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactRequestService",
                        "GetContactRequest",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_contact_requests(
            &mut self,
            request: impl tonic::IntoRequest<super::ListContactRequestsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListContactRequestsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactRequestService/ListContactRequests",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactRequestService",
                        "ListContactRequests",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn accept_contact_request(
            &mut self,
            request: impl tonic::IntoRequest<super::AcceptContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AcceptContactRequestResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactRequestService/AcceptContactRequest",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactRequestService",
                        "AcceptContactRequest",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn decline_contact_request(
            &mut self,
            request: impl tonic::IntoRequest<super::DeclineContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeclineContactRequestResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactRequestService/DeclineContactRequest",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactRequestService",
                        "DeclineContactRequest",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn cancel_contact_request(
            &mut self,
            request: impl tonic::IntoRequest<super::CancelContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CancelContactRequestResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactRequestService/CancelContactRequest",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactRequestService",
                        "CancelContactRequest",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod contact_request_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ContactRequestServiceServer.
    #[async_trait]
    pub trait ContactRequestService: std::marker::Send + std::marker::Sync + 'static {
        async fn send_contact_request(
            &self,
            request: tonic::Request<super::SendContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SendContactRequestResponse>,
            tonic::Status,
        >;
        async fn get_contact_request(
            &self,
            request: tonic::Request<super::GetContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactRequestResponse>,
            tonic::Status,
        >;
        async fn list_contact_requests(
            &self,
            request: tonic::Request<super::ListContactRequestsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListContactRequestsResponse>,
            tonic::Status,
        >;
        async fn accept_contact_request(
            &self,
            request: tonic::Request<super::AcceptContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AcceptContactRequestResponse>,
            tonic::Status,
        >;
        async fn decline_contact_request(
            &self,
            request: tonic::Request<super::DeclineContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeclineContactRequestResponse>,
            tonic::Status,
        >;
        async fn cancel_contact_request(
            &self,
            request: tonic::Request<super::CancelContactRequestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CancelContactRequestResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ContactRequestServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ContactRequestServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>>
    for ContactRequestServiceServer<T>
    where
        T: ContactRequestService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.ContactRequestService/SendContactRequest" => {
                    #[allow(non_camel_case_types)]
                    struct SendContactRequestSvc<T: ContactRequestService>(pub Arc<T>);
                    impl<
                        T: ContactRequestService,
                    > tonic::server::UnaryService<super::SendContactRequestRequest>
                    for SendContactRequestSvc<T> {
                        type Response = super::SendContactRequestResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SendContactRequestRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactRequestService>::send_contact_request(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SendContactRequestSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactRequestService/GetContactRequest" => {
                    #[allow(non_camel_case_types)]
                    struct GetContactRequestSvc<T: ContactRequestService>(pub Arc<T>);
                    impl<
                        T: ContactRequestService,
                    > tonic::server::UnaryService<super::GetContactRequestRequest>
                    for GetContactRequestSvc<T> {
                        type Response = super::GetContactRequestResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetContactRequestRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactRequestService>::get_contact_request(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetContactRequestSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactRequestService/ListContactRequests" => {
                    #[allow(non_camel_case_types)]
                    struct ListContactRequestsSvc<T: ContactRequestService>(pub Arc<T>);
                    impl<
                        T: ContactRequestService,
                    > tonic::server::UnaryService<super::ListContactRequestsRequest>
                    for ListContactRequestsSvc<T> {
                        type Response = super::ListContactRequestsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListContactRequestsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactRequestService>::list_contact_requests(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListContactRequestsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactRequestService/AcceptContactRequest" => {
                    #[allow(non_camel_case_types)]
                    struct AcceptContactRequestSvc<T: ContactRequestService>(pub Arc<T>);
                    impl<
                        T: ContactRequestService,
                    > tonic::server::UnaryService<super::AcceptContactRequestRequest>
                    for AcceptContactRequestSvc<T> {
                        type Response = super::AcceptContactRequestResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::AcceptContactRequestRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactRequestService>::accept_contact_request(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AcceptContactRequestSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactRequestService/DeclineContactRequest" => {
                    #[allow(non_camel_case_types)]
                    struct DeclineContactRequestSvc<T: ContactRequestService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ContactRequestService,
                    > tonic::server::UnaryService<super::DeclineContactRequestRequest>
                    for DeclineContactRequestSvc<T> {
                        type Response = super::DeclineContactRequestResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeclineContactRequestRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactRequestService>::decline_contact_request(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeclineContactRequestSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactRequestService/CancelContactRequest" => {
                    #[allow(non_camel_case_types)]
                    struct CancelContactRequestSvc<T: ContactRequestService>(pub Arc<T>);
                    impl<
                        T: ContactRequestService,
                    > tonic::server::UnaryService<super::CancelContactRequestRequest>
                    for CancelContactRequestSvc<T> {
                        type Response = super::CancelContactRequestResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CancelContactRequestRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactRequestService>::cancel_contact_request(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CancelContactRequestSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for ContactRequestServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.ContactRequestService";
    impl<T> tonic::server::NamedService for ContactRequestServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod contact_tag_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct ContactTagServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ContactTagServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> ContactTagServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> ContactTagServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            ContactTagServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn create_contact_tag(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateContactTagResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/CreateContactTag",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "CreateContactTag",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_contact_tag(
            &mut self,
            request: impl tonic::IntoRequest<super::GetContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactTagResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/GetContactTag",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "GetContactTag",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_contact_tags(
            &mut self,
            request: impl tonic::IntoRequest<super::ListContactTagsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListContactTagsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/ListContactTags",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "ListContactTags",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_contact_tag(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateContactTagResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/UpdateContactTag",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "UpdateContactTag",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_contact_tag(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteContactTagResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/DeleteContactTag",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "DeleteContactTag",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn assign_contact_tag(
            &mut self,
            request: impl tonic::IntoRequest<super::AssignContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AssignContactTagResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/AssignContactTag",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "AssignContactTag",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn unassign_contact_tag(
            &mut self,
            request: impl tonic::IntoRequest<super::UnassignContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnassignContactTagResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/UnassignContactTag",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "UnassignContactTag",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_contact_tags_for_contact(
            &mut self,
            request: impl tonic::IntoRequest<super::ListContactTagsForContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListContactTagsForContactResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/ListContactTagsForContact",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "ListContactTagsForContact",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_tag_contacts(
            &mut self,
            request: impl tonic::IntoRequest<super::ListTagContactsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTagContactsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.ContactTagService/ListTagContacts",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.ContactTagService",
                        "ListTagContacts",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod contact_tag_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ContactTagServiceServer.
    #[async_trait]
    pub trait ContactTagService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_contact_tag(
            &self,
            request: tonic::Request<super::CreateContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateContactTagResponse>,
            tonic::Status,
        >;
        async fn get_contact_tag(
            &self,
            request: tonic::Request<super::GetContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetContactTagResponse>,
            tonic::Status,
        >;
        async fn list_contact_tags(
            &self,
            request: tonic::Request<super::ListContactTagsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListContactTagsResponse>,
            tonic::Status,
        >;
        async fn update_contact_tag(
            &self,
            request: tonic::Request<super::UpdateContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateContactTagResponse>,
            tonic::Status,
        >;
        async fn delete_contact_tag(
            &self,
            request: tonic::Request<super::DeleteContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteContactTagResponse>,
            tonic::Status,
        >;
        async fn assign_contact_tag(
            &self,
            request: tonic::Request<super::AssignContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AssignContactTagResponse>,
            tonic::Status,
        >;
        async fn unassign_contact_tag(
            &self,
            request: tonic::Request<super::UnassignContactTagRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnassignContactTagResponse>,
            tonic::Status,
        >;
        async fn list_contact_tags_for_contact(
            &self,
            request: tonic::Request<super::ListContactTagsForContactRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListContactTagsForContactResponse>,
            tonic::Status,
        >;
        async fn list_tag_contacts(
            &self,
            request: tonic::Request<super::ListTagContactsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListTagContactsResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ContactTagServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ContactTagServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>> for ContactTagServiceServer<T>
    where
        T: ContactTagService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.ContactTagService/CreateContactTag" => {
                    #[allow(non_camel_case_types)]
                    struct CreateContactTagSvc<T: ContactTagService>(pub Arc<T>);
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<super::CreateContactTagRequest>
                    for CreateContactTagSvc<T> {
                        type Response = super::CreateContactTagResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateContactTagRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::create_contact_tag(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateContactTagSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactTagService/GetContactTag" => {
                    #[allow(non_camel_case_types)]
                    struct GetContactTagSvc<T: ContactTagService>(pub Arc<T>);
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<super::GetContactTagRequest>
                    for GetContactTagSvc<T> {
                        type Response = super::GetContactTagResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetContactTagRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::get_contact_tag(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetContactTagSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactTagService/ListContactTags" => {
                    #[allow(non_camel_case_types)]
                    struct ListContactTagsSvc<T: ContactTagService>(pub Arc<T>);
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<super::ListContactTagsRequest>
                    for ListContactTagsSvc<T> {
                        type Response = super::ListContactTagsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListContactTagsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::list_contact_tags(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListContactTagsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactTagService/UpdateContactTag" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateContactTagSvc<T: ContactTagService>(pub Arc<T>);
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<super::UpdateContactTagRequest>
                    for UpdateContactTagSvc<T> {
                        type Response = super::UpdateContactTagResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateContactTagRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::update_contact_tag(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateContactTagSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactTagService/DeleteContactTag" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteContactTagSvc<T: ContactTagService>(pub Arc<T>);
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<super::DeleteContactTagRequest>
                    for DeleteContactTagSvc<T> {
                        type Response = super::DeleteContactTagResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteContactTagRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::delete_contact_tag(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteContactTagSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactTagService/AssignContactTag" => {
                    #[allow(non_camel_case_types)]
                    struct AssignContactTagSvc<T: ContactTagService>(pub Arc<T>);
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<super::AssignContactTagRequest>
                    for AssignContactTagSvc<T> {
                        type Response = super::AssignContactTagResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::AssignContactTagRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::assign_contact_tag(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AssignContactTagSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactTagService/UnassignContactTag" => {
                    #[allow(non_camel_case_types)]
                    struct UnassignContactTagSvc<T: ContactTagService>(pub Arc<T>);
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<super::UnassignContactTagRequest>
                    for UnassignContactTagSvc<T> {
                        type Response = super::UnassignContactTagResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UnassignContactTagRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::unassign_contact_tag(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UnassignContactTagSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactTagService/ListContactTagsForContact" => {
                    #[allow(non_camel_case_types)]
                    struct ListContactTagsForContactSvc<T: ContactTagService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<
                        super::ListContactTagsForContactRequest,
                    > for ListContactTagsForContactSvc<T> {
                        type Response = super::ListContactTagsForContactResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListContactTagsForContactRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::list_contact_tags_for_contact(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListContactTagsForContactSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.ContactTagService/ListTagContacts" => {
                    #[allow(non_camel_case_types)]
                    struct ListTagContactsSvc<T: ContactTagService>(pub Arc<T>);
                    impl<
                        T: ContactTagService,
                    > tonic::server::UnaryService<super::ListTagContactsRequest>
                    for ListTagContactsSvc<T> {
                        type Response = super::ListTagContactsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListTagContactsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ContactTagService>::list_tag_contacts(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListTagContactsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for ContactTagServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.ContactTagService";
    impl<T> tonic::server::NamedService for ContactTagServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod emoji_pack_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct EmojiPackServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl EmojiPackServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> EmojiPackServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> EmojiPackServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            EmojiPackServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn list_emoji_packs(
            &mut self,
            request: impl tonic::IntoRequest<super::ListEmojiPacksRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListEmojiPacksResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.EmojiPackService/ListEmojiPacks",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.EmojiPackService",
                        "ListEmojiPacks",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_emoji_pack(
            &mut self,
            request: impl tonic::IntoRequest<super::GetEmojiPackRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetEmojiPackResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.EmojiPackService/GetEmojiPack",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.EmojiPackService",
                        "GetEmojiPack",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn add_user_emoji_pack(
            &mut self,
            request: impl tonic::IntoRequest<super::AddUserEmojiPackRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AddUserEmojiPackResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.EmojiPackService/AddUserEmojiPack",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.EmojiPackService",
                        "AddUserEmojiPack",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_user_emoji_pack(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateUserEmojiPackRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateUserEmojiPackResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.EmojiPackService/UpdateUserEmojiPack",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.EmojiPackService",
                        "UpdateUserEmojiPack",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn remove_user_emoji_pack(
            &mut self,
            request: impl tonic::IntoRequest<super::RemoveUserEmojiPackRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveUserEmojiPackResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.EmojiPackService/RemoveUserEmojiPack",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.EmojiPackService",
                        "RemoveUserEmojiPack",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod emoji_pack_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with EmojiPackServiceServer.
    #[async_trait]
    pub trait EmojiPackService: std::marker::Send + std::marker::Sync + 'static {
        async fn list_emoji_packs(
            &self,
            request: tonic::Request<super::ListEmojiPacksRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListEmojiPacksResponse>,
            tonic::Status,
        >;
        async fn get_emoji_pack(
            &self,
            request: tonic::Request<super::GetEmojiPackRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetEmojiPackResponse>,
            tonic::Status,
        >;
        async fn add_user_emoji_pack(
            &self,
            request: tonic::Request<super::AddUserEmojiPackRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AddUserEmojiPackResponse>,
            tonic::Status,
        >;
        async fn update_user_emoji_pack(
            &self,
            request: tonic::Request<super::UpdateUserEmojiPackRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateUserEmojiPackResponse>,
            tonic::Status,
        >;
        async fn remove_user_emoji_pack(
            &self,
            request: tonic::Request<super::RemoveUserEmojiPackRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveUserEmojiPackResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct EmojiPackServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> EmojiPackServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>> for EmojiPackServiceServer<T>
    where
        T: EmojiPackService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.EmojiPackService/ListEmojiPacks" => {
                    #[allow(non_camel_case_types)]
                    struct ListEmojiPacksSvc<T: EmojiPackService>(pub Arc<T>);
                    impl<
                        T: EmojiPackService,
                    > tonic::server::UnaryService<super::ListEmojiPacksRequest>
                    for ListEmojiPacksSvc<T> {
                        type Response = super::ListEmojiPacksResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListEmojiPacksRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as EmojiPackService>::list_emoji_packs(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListEmojiPacksSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.EmojiPackService/GetEmojiPack" => {
                    #[allow(non_camel_case_types)]
                    struct GetEmojiPackSvc<T: EmojiPackService>(pub Arc<T>);
                    impl<
                        T: EmojiPackService,
                    > tonic::server::UnaryService<super::GetEmojiPackRequest>
                    for GetEmojiPackSvc<T> {
                        type Response = super::GetEmojiPackResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetEmojiPackRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as EmojiPackService>::get_emoji_pack(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetEmojiPackSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.EmojiPackService/AddUserEmojiPack" => {
                    #[allow(non_camel_case_types)]
                    struct AddUserEmojiPackSvc<T: EmojiPackService>(pub Arc<T>);
                    impl<
                        T: EmojiPackService,
                    > tonic::server::UnaryService<super::AddUserEmojiPackRequest>
                    for AddUserEmojiPackSvc<T> {
                        type Response = super::AddUserEmojiPackResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::AddUserEmojiPackRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as EmojiPackService>::add_user_emoji_pack(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AddUserEmojiPackSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.EmojiPackService/UpdateUserEmojiPack" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateUserEmojiPackSvc<T: EmojiPackService>(pub Arc<T>);
                    impl<
                        T: EmojiPackService,
                    > tonic::server::UnaryService<super::UpdateUserEmojiPackRequest>
                    for UpdateUserEmojiPackSvc<T> {
                        type Response = super::UpdateUserEmojiPackResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateUserEmojiPackRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as EmojiPackService>::update_user_emoji_pack(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateUserEmojiPackSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.EmojiPackService/RemoveUserEmojiPack" => {
                    #[allow(non_camel_case_types)]
                    struct RemoveUserEmojiPackSvc<T: EmojiPackService>(pub Arc<T>);
                    impl<
                        T: EmojiPackService,
                    > tonic::server::UnaryService<super::RemoveUserEmojiPackRequest>
                    for RemoveUserEmojiPackSvc<T> {
                        type Response = super::RemoveUserEmojiPackResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RemoveUserEmojiPackRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as EmojiPackService>::remove_user_emoji_pack(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RemoveUserEmojiPackSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for EmojiPackServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.EmojiPackService";
    impl<T> tonic::server::NamedService for EmojiPackServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod meeting_service_client {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    use tonic::codegen::http::Uri;
    #[derive(Debug, Clone)]
    pub struct MeetingServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl MeetingServiceClient<tonic::transport::Channel> {
        /// Attempt to create a new client by connecting to a given endpoint.
        pub async fn connect<D>(dst: D) -> Result<Self, tonic::transport::Error>
        where
            D: TryInto<tonic::transport::Endpoint>,
            D::Error: Into<StdError>,
        {
            let conn = tonic::transport::Endpoint::new(dst)?.connect().await?;
            Ok(Self::new(conn))
        }
    }
    impl<T> MeetingServiceClient<T>
    where
        T: tonic::client::GrpcService<tonic::body::Body>,
        T::Error: Into<StdError>,
        T::ResponseBody: Body<Data = Bytes> + std::marker::Send + 'static,
        <T::ResponseBody as Body>::Error: Into<StdError> + std::marker::Send,
    {
        pub fn new(inner: T) -> Self {
            let inner = tonic::client::Grpc::new(inner);
            Self { inner }
        }
        pub fn with_origin(inner: T, origin: Uri) -> Self {
            let inner = tonic::client::Grpc::with_origin(inner, origin);
            Self { inner }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> MeetingServiceClient<InterceptedService<T, F>>
        where
            F: tonic::service::Interceptor,
            T::ResponseBody: Default,
            T: tonic::codegen::Service<
                http::Request<tonic::body::Body>,
                Response = http::Response<
                    <T as tonic::client::GrpcService<tonic::body::Body>>::ResponseBody,
                >,
            >,
            <T as tonic::codegen::Service<
                http::Request<tonic::body::Body>,
            >>::Error: Into<StdError> + std::marker::Send + std::marker::Sync,
        {
            MeetingServiceClient::new(InterceptedService::new(inner, interceptor))
        }
        /// Compress requests with the given encoding.
        ///
        /// This requires the server to support it otherwise it might respond with an
        /// error.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.send_compressed(encoding);
            self
        }
        /// Enable decompressing responses.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.inner = self.inner.accept_compressed(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_decoding_message_size(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.inner = self.inner.max_encoding_message_size(limit);
            self
        }
        pub async fn create_meeting(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateMeetingResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/CreateMeeting",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "CreateMeeting",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_meeting(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/GetMeeting",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "GetMeeting",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_meeting_detail(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMeetingDetailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingDetailResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/GetMeetingDetail",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "GetMeetingDetail",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_meetings(
            &mut self,
            request: impl tonic::IntoRequest<super::ListMeetingsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMeetingsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/ListMeetings",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "ListMeetings",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_meeting(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMeetingResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/UpdateMeeting",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "UpdateMeeting",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_meeting(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMeetingResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/DeleteMeeting",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "DeleteMeeting",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn pause_meeting(
            &mut self,
            request: impl tonic::IntoRequest<super::PauseMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PauseMeetingResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/PauseMeeting",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "PauseMeeting",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn resume_meeting(
            &mut self,
            request: impl tonic::IntoRequest<super::ResumeMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResumeMeetingResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/ResumeMeeting",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "ResumeMeeting",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn finish_meeting(
            &mut self,
            request: impl tonic::IntoRequest<super::FinishMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::FinishMeetingResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/FinishMeeting",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "FinishMeeting",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn attach_meeting_audio(
            &mut self,
            request: impl tonic::IntoRequest<super::AttachMeetingAudioRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AttachMeetingAudioResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/AttachMeetingAudio",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "AttachMeetingAudio",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn complete_meeting_refinement(
            &mut self,
            request: impl tonic::IntoRequest<super::CompleteMeetingRefinementRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CompleteMeetingRefinementResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/CompleteMeetingRefinement",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "CompleteMeetingRefinement",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn start_meeting_refine(
            &mut self,
            request: impl tonic::IntoRequest<super::StartMeetingRefineRequest>,
        ) -> std::result::Result<
            tonic::Response<super::StartMeetingRefineResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/StartMeetingRefine",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "StartMeetingRefine",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn complete_meeting_refine(
            &mut self,
            request: impl tonic::IntoRequest<super::CompleteMeetingRefineRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CompleteMeetingRefineResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/CompleteMeetingRefine",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "CompleteMeetingRefine",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn fail_meeting_refine(
            &mut self,
            request: impl tonic::IntoRequest<super::FailMeetingRefineRequest>,
        ) -> std::result::Result<
            tonic::Response<super::FailMeetingRefineResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/FailMeetingRefine",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "FailMeetingRefine",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn start_meeting_minutes(
            &mut self,
            request: impl tonic::IntoRequest<super::StartMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::StartMeetingMinutesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/StartMeetingMinutes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "StartMeetingMinutes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn complete_meeting_minutes(
            &mut self,
            request: impl tonic::IntoRequest<super::CompleteMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CompleteMeetingMinutesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/CompleteMeetingMinutes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "CompleteMeetingMinutes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn fail_meeting_minutes(
            &mut self,
            request: impl tonic::IntoRequest<super::FailMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::FailMeetingMinutesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/FailMeetingMinutes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "FailMeetingMinutes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_meeting_speaker(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateMeetingSpeakerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateMeetingSpeakerResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/CreateMeetingSpeaker",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "CreateMeetingSpeaker",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_meeting_speaker(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMeetingSpeakerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingSpeakerResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/GetMeetingSpeaker",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "GetMeetingSpeaker",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_meeting_speakers(
            &mut self,
            request: impl tonic::IntoRequest<super::ListMeetingSpeakersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMeetingSpeakersResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/ListMeetingSpeakers",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "ListMeetingSpeakers",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_meeting_speaker(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateMeetingSpeakerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMeetingSpeakerResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/UpdateMeetingSpeaker",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "UpdateMeetingSpeaker",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_meeting_speaker(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteMeetingSpeakerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMeetingSpeakerResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/DeleteMeetingSpeaker",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "DeleteMeetingSpeaker",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn create_meeting_segment(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateMeetingSegmentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateMeetingSegmentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/CreateMeetingSegment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "CreateMeetingSegment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn append_meeting_segments(
            &mut self,
            request: impl tonic::IntoRequest<super::AppendMeetingSegmentsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AppendMeetingSegmentsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/AppendMeetingSegments",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "AppendMeetingSegments",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_meeting_segment(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMeetingSegmentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingSegmentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/GetMeetingSegment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "GetMeetingSegment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_meeting_segments(
            &mut self,
            request: impl tonic::IntoRequest<super::ListMeetingSegmentsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMeetingSegmentsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/ListMeetingSegments",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "ListMeetingSegments",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_meeting_segment(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateMeetingSegmentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMeetingSegmentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/UpdateMeetingSegment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "UpdateMeetingSegment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_meeting_segment(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteMeetingSegmentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMeetingSegmentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/DeleteMeetingSegment",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "DeleteMeetingSegment",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_meeting_minutes(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingMinutesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/GetMeetingMinutes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "GetMeetingMinutes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_meeting_minutes(
            &mut self,
            request: impl tonic::IntoRequest<super::ListMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMeetingMinutesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/ListMeetingMinutes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "ListMeetingMinutes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn save_meeting_minutes(
            &mut self,
            request: impl tonic::IntoRequest<super::SaveMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SaveMeetingMinutesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/SaveMeetingMinutes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "SaveMeetingMinutes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_meeting_minutes(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMeetingMinutesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/UpdateMeetingMinutes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "UpdateMeetingMinutes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_meeting_minutes(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMeetingMinutesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.conversation.MeetingService/DeleteMeetingMinutes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.conversation.MeetingService",
                        "DeleteMeetingMinutes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod meeting_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with MeetingServiceServer.
    #[async_trait]
    pub trait MeetingService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_meeting(
            &self,
            request: tonic::Request<super::CreateMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateMeetingResponse>,
            tonic::Status,
        >;
        async fn get_meeting(
            &self,
            request: tonic::Request<super::GetMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingResponse>,
            tonic::Status,
        >;
        async fn get_meeting_detail(
            &self,
            request: tonic::Request<super::GetMeetingDetailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingDetailResponse>,
            tonic::Status,
        >;
        async fn list_meetings(
            &self,
            request: tonic::Request<super::ListMeetingsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMeetingsResponse>,
            tonic::Status,
        >;
        async fn update_meeting(
            &self,
            request: tonic::Request<super::UpdateMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMeetingResponse>,
            tonic::Status,
        >;
        async fn delete_meeting(
            &self,
            request: tonic::Request<super::DeleteMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMeetingResponse>,
            tonic::Status,
        >;
        async fn pause_meeting(
            &self,
            request: tonic::Request<super::PauseMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PauseMeetingResponse>,
            tonic::Status,
        >;
        async fn resume_meeting(
            &self,
            request: tonic::Request<super::ResumeMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResumeMeetingResponse>,
            tonic::Status,
        >;
        async fn finish_meeting(
            &self,
            request: tonic::Request<super::FinishMeetingRequest>,
        ) -> std::result::Result<
            tonic::Response<super::FinishMeetingResponse>,
            tonic::Status,
        >;
        async fn attach_meeting_audio(
            &self,
            request: tonic::Request<super::AttachMeetingAudioRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AttachMeetingAudioResponse>,
            tonic::Status,
        >;
        async fn complete_meeting_refinement(
            &self,
            request: tonic::Request<super::CompleteMeetingRefinementRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CompleteMeetingRefinementResponse>,
            tonic::Status,
        >;
        async fn start_meeting_refine(
            &self,
            request: tonic::Request<super::StartMeetingRefineRequest>,
        ) -> std::result::Result<
            tonic::Response<super::StartMeetingRefineResponse>,
            tonic::Status,
        >;
        async fn complete_meeting_refine(
            &self,
            request: tonic::Request<super::CompleteMeetingRefineRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CompleteMeetingRefineResponse>,
            tonic::Status,
        >;
        async fn fail_meeting_refine(
            &self,
            request: tonic::Request<super::FailMeetingRefineRequest>,
        ) -> std::result::Result<
            tonic::Response<super::FailMeetingRefineResponse>,
            tonic::Status,
        >;
        async fn start_meeting_minutes(
            &self,
            request: tonic::Request<super::StartMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::StartMeetingMinutesResponse>,
            tonic::Status,
        >;
        async fn complete_meeting_minutes(
            &self,
            request: tonic::Request<super::CompleteMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CompleteMeetingMinutesResponse>,
            tonic::Status,
        >;
        async fn fail_meeting_minutes(
            &self,
            request: tonic::Request<super::FailMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::FailMeetingMinutesResponse>,
            tonic::Status,
        >;
        async fn create_meeting_speaker(
            &self,
            request: tonic::Request<super::CreateMeetingSpeakerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateMeetingSpeakerResponse>,
            tonic::Status,
        >;
        async fn get_meeting_speaker(
            &self,
            request: tonic::Request<super::GetMeetingSpeakerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingSpeakerResponse>,
            tonic::Status,
        >;
        async fn list_meeting_speakers(
            &self,
            request: tonic::Request<super::ListMeetingSpeakersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMeetingSpeakersResponse>,
            tonic::Status,
        >;
        async fn update_meeting_speaker(
            &self,
            request: tonic::Request<super::UpdateMeetingSpeakerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMeetingSpeakerResponse>,
            tonic::Status,
        >;
        async fn delete_meeting_speaker(
            &self,
            request: tonic::Request<super::DeleteMeetingSpeakerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMeetingSpeakerResponse>,
            tonic::Status,
        >;
        async fn create_meeting_segment(
            &self,
            request: tonic::Request<super::CreateMeetingSegmentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateMeetingSegmentResponse>,
            tonic::Status,
        >;
        async fn append_meeting_segments(
            &self,
            request: tonic::Request<super::AppendMeetingSegmentsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::AppendMeetingSegmentsResponse>,
            tonic::Status,
        >;
        async fn get_meeting_segment(
            &self,
            request: tonic::Request<super::GetMeetingSegmentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingSegmentResponse>,
            tonic::Status,
        >;
        async fn list_meeting_segments(
            &self,
            request: tonic::Request<super::ListMeetingSegmentsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMeetingSegmentsResponse>,
            tonic::Status,
        >;
        async fn update_meeting_segment(
            &self,
            request: tonic::Request<super::UpdateMeetingSegmentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMeetingSegmentResponse>,
            tonic::Status,
        >;
        async fn delete_meeting_segment(
            &self,
            request: tonic::Request<super::DeleteMeetingSegmentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMeetingSegmentResponse>,
            tonic::Status,
        >;
        async fn get_meeting_minutes(
            &self,
            request: tonic::Request<super::GetMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMeetingMinutesResponse>,
            tonic::Status,
        >;
        async fn list_meeting_minutes(
            &self,
            request: tonic::Request<super::ListMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMeetingMinutesResponse>,
            tonic::Status,
        >;
        async fn save_meeting_minutes(
            &self,
            request: tonic::Request<super::SaveMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SaveMeetingMinutesResponse>,
            tonic::Status,
        >;
        async fn update_meeting_minutes(
            &self,
            request: tonic::Request<super::UpdateMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateMeetingMinutesResponse>,
            tonic::Status,
        >;
        async fn delete_meeting_minutes(
            &self,
            request: tonic::Request<super::DeleteMeetingMinutesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteMeetingMinutesResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct MeetingServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> MeetingServiceServer<T> {
        pub fn new(inner: T) -> Self {
            Self::from_arc(Arc::new(inner))
        }
        pub fn from_arc(inner: Arc<T>) -> Self {
            Self {
                inner,
                accept_compression_encodings: Default::default(),
                send_compression_encodings: Default::default(),
                max_decoding_message_size: None,
                max_encoding_message_size: None,
            }
        }
        pub fn with_interceptor<F>(
            inner: T,
            interceptor: F,
        ) -> InterceptedService<Self, F>
        where
            F: tonic::service::Interceptor,
        {
            InterceptedService::new(Self::new(inner), interceptor)
        }
        /// Enable decompressing requests with the given encoding.
        #[must_use]
        pub fn accept_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.accept_compression_encodings.enable(encoding);
            self
        }
        /// Compress responses with the given encoding, if the client supports it.
        #[must_use]
        pub fn send_compressed(mut self, encoding: CompressionEncoding) -> Self {
            self.send_compression_encodings.enable(encoding);
            self
        }
        /// Limits the maximum size of a decoded message.
        ///
        /// Default: `4MB`
        #[must_use]
        pub fn max_decoding_message_size(mut self, limit: usize) -> Self {
            self.max_decoding_message_size = Some(limit);
            self
        }
        /// Limits the maximum size of an encoded message.
        ///
        /// Default: `usize::MAX`
        #[must_use]
        pub fn max_encoding_message_size(mut self, limit: usize) -> Self {
            self.max_encoding_message_size = Some(limit);
            self
        }
    }
    impl<T, B> tonic::codegen::Service<http::Request<B>> for MeetingServiceServer<T>
    where
        T: MeetingService,
        B: Body + std::marker::Send + 'static,
        B::Error: Into<StdError> + std::marker::Send + 'static,
    {
        type Response = http::Response<tonic::body::Body>;
        type Error = std::convert::Infallible;
        type Future = BoxFuture<Self::Response, Self::Error>;
        fn poll_ready(
            &mut self,
            _cx: &mut Context<'_>,
        ) -> Poll<std::result::Result<(), Self::Error>> {
            Poll::Ready(Ok(()))
        }
        fn call(&mut self, req: http::Request<B>) -> Self::Future {
            match req.uri().path() {
                "/lobehub.v1.conversation.MeetingService/CreateMeeting" => {
                    #[allow(non_camel_case_types)]
                    struct CreateMeetingSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::CreateMeetingRequest>
                    for CreateMeetingSvc<T> {
                        type Response = super::CreateMeetingResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateMeetingRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::create_meeting(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateMeetingSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/GetMeeting" => {
                    #[allow(non_camel_case_types)]
                    struct GetMeetingSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::GetMeetingRequest>
                    for GetMeetingSvc<T> {
                        type Response = super::GetMeetingResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMeetingRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::get_meeting(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMeetingSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/GetMeetingDetail" => {
                    #[allow(non_camel_case_types)]
                    struct GetMeetingDetailSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::GetMeetingDetailRequest>
                    for GetMeetingDetailSvc<T> {
                        type Response = super::GetMeetingDetailResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMeetingDetailRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::get_meeting_detail(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMeetingDetailSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/ListMeetings" => {
                    #[allow(non_camel_case_types)]
                    struct ListMeetingsSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::ListMeetingsRequest>
                    for ListMeetingsSvc<T> {
                        type Response = super::ListMeetingsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListMeetingsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::list_meetings(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListMeetingsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/UpdateMeeting" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateMeetingSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::UpdateMeetingRequest>
                    for UpdateMeetingSvc<T> {
                        type Response = super::UpdateMeetingResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateMeetingRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::update_meeting(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateMeetingSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/DeleteMeeting" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteMeetingSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::DeleteMeetingRequest>
                    for DeleteMeetingSvc<T> {
                        type Response = super::DeleteMeetingResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteMeetingRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::delete_meeting(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteMeetingSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/PauseMeeting" => {
                    #[allow(non_camel_case_types)]
                    struct PauseMeetingSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::PauseMeetingRequest>
                    for PauseMeetingSvc<T> {
                        type Response = super::PauseMeetingResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::PauseMeetingRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::pause_meeting(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = PauseMeetingSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/ResumeMeeting" => {
                    #[allow(non_camel_case_types)]
                    struct ResumeMeetingSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::ResumeMeetingRequest>
                    for ResumeMeetingSvc<T> {
                        type Response = super::ResumeMeetingResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ResumeMeetingRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::resume_meeting(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ResumeMeetingSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/FinishMeeting" => {
                    #[allow(non_camel_case_types)]
                    struct FinishMeetingSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::FinishMeetingRequest>
                    for FinishMeetingSvc<T> {
                        type Response = super::FinishMeetingResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::FinishMeetingRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::finish_meeting(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = FinishMeetingSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/AttachMeetingAudio" => {
                    #[allow(non_camel_case_types)]
                    struct AttachMeetingAudioSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::AttachMeetingAudioRequest>
                    for AttachMeetingAudioSvc<T> {
                        type Response = super::AttachMeetingAudioResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::AttachMeetingAudioRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::attach_meeting_audio(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AttachMeetingAudioSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/CompleteMeetingRefinement" => {
                    #[allow(non_camel_case_types)]
                    struct CompleteMeetingRefinementSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<
                        super::CompleteMeetingRefinementRequest,
                    > for CompleteMeetingRefinementSvc<T> {
                        type Response = super::CompleteMeetingRefinementResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::CompleteMeetingRefinementRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::complete_meeting_refinement(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CompleteMeetingRefinementSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/StartMeetingRefine" => {
                    #[allow(non_camel_case_types)]
                    struct StartMeetingRefineSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::StartMeetingRefineRequest>
                    for StartMeetingRefineSvc<T> {
                        type Response = super::StartMeetingRefineResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::StartMeetingRefineRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::start_meeting_refine(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = StartMeetingRefineSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/CompleteMeetingRefine" => {
                    #[allow(non_camel_case_types)]
                    struct CompleteMeetingRefineSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::CompleteMeetingRefineRequest>
                    for CompleteMeetingRefineSvc<T> {
                        type Response = super::CompleteMeetingRefineResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CompleteMeetingRefineRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::complete_meeting_refine(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CompleteMeetingRefineSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/FailMeetingRefine" => {
                    #[allow(non_camel_case_types)]
                    struct FailMeetingRefineSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::FailMeetingRefineRequest>
                    for FailMeetingRefineSvc<T> {
                        type Response = super::FailMeetingRefineResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::FailMeetingRefineRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::fail_meeting_refine(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = FailMeetingRefineSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/StartMeetingMinutes" => {
                    #[allow(non_camel_case_types)]
                    struct StartMeetingMinutesSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::StartMeetingMinutesRequest>
                    for StartMeetingMinutesSvc<T> {
                        type Response = super::StartMeetingMinutesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::StartMeetingMinutesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::start_meeting_minutes(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = StartMeetingMinutesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/CompleteMeetingMinutes" => {
                    #[allow(non_camel_case_types)]
                    struct CompleteMeetingMinutesSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::CompleteMeetingMinutesRequest>
                    for CompleteMeetingMinutesSvc<T> {
                        type Response = super::CompleteMeetingMinutesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CompleteMeetingMinutesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::complete_meeting_minutes(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CompleteMeetingMinutesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/FailMeetingMinutes" => {
                    #[allow(non_camel_case_types)]
                    struct FailMeetingMinutesSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::FailMeetingMinutesRequest>
                    for FailMeetingMinutesSvc<T> {
                        type Response = super::FailMeetingMinutesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::FailMeetingMinutesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::fail_meeting_minutes(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = FailMeetingMinutesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/CreateMeetingSpeaker" => {
                    #[allow(non_camel_case_types)]
                    struct CreateMeetingSpeakerSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::CreateMeetingSpeakerRequest>
                    for CreateMeetingSpeakerSvc<T> {
                        type Response = super::CreateMeetingSpeakerResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateMeetingSpeakerRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::create_meeting_speaker(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateMeetingSpeakerSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/GetMeetingSpeaker" => {
                    #[allow(non_camel_case_types)]
                    struct GetMeetingSpeakerSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::GetMeetingSpeakerRequest>
                    for GetMeetingSpeakerSvc<T> {
                        type Response = super::GetMeetingSpeakerResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMeetingSpeakerRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::get_meeting_speaker(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMeetingSpeakerSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/ListMeetingSpeakers" => {
                    #[allow(non_camel_case_types)]
                    struct ListMeetingSpeakersSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::ListMeetingSpeakersRequest>
                    for ListMeetingSpeakersSvc<T> {
                        type Response = super::ListMeetingSpeakersResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListMeetingSpeakersRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::list_meeting_speakers(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListMeetingSpeakersSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/UpdateMeetingSpeaker" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateMeetingSpeakerSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::UpdateMeetingSpeakerRequest>
                    for UpdateMeetingSpeakerSvc<T> {
                        type Response = super::UpdateMeetingSpeakerResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateMeetingSpeakerRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::update_meeting_speaker(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateMeetingSpeakerSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/DeleteMeetingSpeaker" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteMeetingSpeakerSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::DeleteMeetingSpeakerRequest>
                    for DeleteMeetingSpeakerSvc<T> {
                        type Response = super::DeleteMeetingSpeakerResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteMeetingSpeakerRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::delete_meeting_speaker(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteMeetingSpeakerSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/CreateMeetingSegment" => {
                    #[allow(non_camel_case_types)]
                    struct CreateMeetingSegmentSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::CreateMeetingSegmentRequest>
                    for CreateMeetingSegmentSvc<T> {
                        type Response = super::CreateMeetingSegmentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateMeetingSegmentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::create_meeting_segment(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateMeetingSegmentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/AppendMeetingSegments" => {
                    #[allow(non_camel_case_types)]
                    struct AppendMeetingSegmentsSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::AppendMeetingSegmentsRequest>
                    for AppendMeetingSegmentsSvc<T> {
                        type Response = super::AppendMeetingSegmentsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::AppendMeetingSegmentsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::append_meeting_segments(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = AppendMeetingSegmentsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/GetMeetingSegment" => {
                    #[allow(non_camel_case_types)]
                    struct GetMeetingSegmentSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::GetMeetingSegmentRequest>
                    for GetMeetingSegmentSvc<T> {
                        type Response = super::GetMeetingSegmentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMeetingSegmentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::get_meeting_segment(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMeetingSegmentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/ListMeetingSegments" => {
                    #[allow(non_camel_case_types)]
                    struct ListMeetingSegmentsSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::ListMeetingSegmentsRequest>
                    for ListMeetingSegmentsSvc<T> {
                        type Response = super::ListMeetingSegmentsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListMeetingSegmentsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::list_meeting_segments(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListMeetingSegmentsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/UpdateMeetingSegment" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateMeetingSegmentSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::UpdateMeetingSegmentRequest>
                    for UpdateMeetingSegmentSvc<T> {
                        type Response = super::UpdateMeetingSegmentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateMeetingSegmentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::update_meeting_segment(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateMeetingSegmentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/DeleteMeetingSegment" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteMeetingSegmentSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::DeleteMeetingSegmentRequest>
                    for DeleteMeetingSegmentSvc<T> {
                        type Response = super::DeleteMeetingSegmentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteMeetingSegmentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::delete_meeting_segment(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteMeetingSegmentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/GetMeetingMinutes" => {
                    #[allow(non_camel_case_types)]
                    struct GetMeetingMinutesSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::GetMeetingMinutesRequest>
                    for GetMeetingMinutesSvc<T> {
                        type Response = super::GetMeetingMinutesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMeetingMinutesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::get_meeting_minutes(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetMeetingMinutesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/ListMeetingMinutes" => {
                    #[allow(non_camel_case_types)]
                    struct ListMeetingMinutesSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::ListMeetingMinutesRequest>
                    for ListMeetingMinutesSvc<T> {
                        type Response = super::ListMeetingMinutesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListMeetingMinutesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::list_meeting_minutes(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListMeetingMinutesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/SaveMeetingMinutes" => {
                    #[allow(non_camel_case_types)]
                    struct SaveMeetingMinutesSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::SaveMeetingMinutesRequest>
                    for SaveMeetingMinutesSvc<T> {
                        type Response = super::SaveMeetingMinutesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SaveMeetingMinutesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::save_meeting_minutes(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = SaveMeetingMinutesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/UpdateMeetingMinutes" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateMeetingMinutesSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::UpdateMeetingMinutesRequest>
                    for UpdateMeetingMinutesSvc<T> {
                        type Response = super::UpdateMeetingMinutesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateMeetingMinutesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::update_meeting_minutes(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateMeetingMinutesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.conversation.MeetingService/DeleteMeetingMinutes" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteMeetingMinutesSvc<T: MeetingService>(pub Arc<T>);
                    impl<
                        T: MeetingService,
                    > tonic::server::UnaryService<super::DeleteMeetingMinutesRequest>
                    for DeleteMeetingMinutesSvc<T> {
                        type Response = super::DeleteMeetingMinutesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteMeetingMinutesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MeetingService>::delete_meeting_minutes(
                                        &inner,
                                        request,
                                    )
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteMeetingMinutesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                _ => {
                    Box::pin(async move {
                        let mut response = http::Response::new(
                            tonic::body::Body::default(),
                        );
                        let headers = response.headers_mut();
                        headers
                            .insert(
                                tonic::Status::GRPC_STATUS,
                                (tonic::Code::Unimplemented as i32).into(),
                            );
                        headers
                            .insert(
                                http::header::CONTENT_TYPE,
                                tonic::metadata::GRPC_CONTENT_TYPE,
                            );
                        Ok(response)
                    })
                }
            }
        }
    }
    impl<T> Clone for MeetingServiceServer<T> {
        fn clone(&self) -> Self {
            let inner = self.inner.clone();
            Self {
                inner,
                accept_compression_encodings: self.accept_compression_encodings,
                send_compression_encodings: self.send_compression_encodings,
                max_decoding_message_size: self.max_decoding_message_size,
                max_encoding_message_size: self.max_encoding_message_size,
            }
        }
    }
    /// Generated gRPC service name
    pub const SERVICE_NAME: &str = "lobehub.v1.conversation.MeetingService";
    impl<T> tonic::server::NamedService for MeetingServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
