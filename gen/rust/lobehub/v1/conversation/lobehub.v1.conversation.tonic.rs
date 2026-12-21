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
