// @generated
/// Generated client implementations.
pub mod agent_mail_service_client {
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
    pub struct AgentMailServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl AgentMailServiceClient<tonic::transport::Channel> {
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
    impl<T> AgentMailServiceClient<T>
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
        ) -> AgentMailServiceClient<InterceptedService<T, F>>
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
            AgentMailServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn record_agent_mail(
            &mut self,
            request: impl tonic::IntoRequest<super::RecordAgentMailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecordAgentMailResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentMailService/RecordAgentMail",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentMailService",
                        "RecordAgentMail",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_agent_mail(
            &mut self,
            request: impl tonic::IntoRequest<super::GetAgentMailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetAgentMailResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentMailService/GetAgentMail",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentMailService",
                        "GetAgentMail",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_agent_mails(
            &mut self,
            request: impl tonic::IntoRequest<super::ListAgentMailsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAgentMailsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentMailService/ListAgentMails",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentMailService",
                        "ListAgentMails",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_agent_mail_thread(
            &mut self,
            request: impl tonic::IntoRequest<super::ListAgentMailThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAgentMailThreadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentMailService/ListAgentMailThread",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentMailService",
                        "ListAgentMailThread",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_agent_mailboxes(
            &mut self,
            request: impl tonic::IntoRequest<super::ListAgentMailboxesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAgentMailboxesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentMailService/ListAgentMailboxes",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentMailService",
                        "ListAgentMailboxes",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn mark_agent_mail_read(
            &mut self,
            request: impl tonic::IntoRequest<super::MarkAgentMailReadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkAgentMailReadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentMailService/MarkAgentMailRead",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentMailService",
                        "MarkAgentMailRead",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_agent_mail(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteAgentMailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteAgentMailResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentMailService/DeleteAgentMail",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentMailService",
                        "DeleteAgentMail",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod agent_mail_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with AgentMailServiceServer.
    #[async_trait]
    pub trait AgentMailService: std::marker::Send + std::marker::Sync + 'static {
        async fn record_agent_mail(
            &self,
            request: tonic::Request<super::RecordAgentMailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecordAgentMailResponse>,
            tonic::Status,
        >;
        async fn get_agent_mail(
            &self,
            request: tonic::Request<super::GetAgentMailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetAgentMailResponse>,
            tonic::Status,
        >;
        async fn list_agent_mails(
            &self,
            request: tonic::Request<super::ListAgentMailsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAgentMailsResponse>,
            tonic::Status,
        >;
        async fn list_agent_mail_thread(
            &self,
            request: tonic::Request<super::ListAgentMailThreadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAgentMailThreadResponse>,
            tonic::Status,
        >;
        async fn list_agent_mailboxes(
            &self,
            request: tonic::Request<super::ListAgentMailboxesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAgentMailboxesResponse>,
            tonic::Status,
        >;
        async fn mark_agent_mail_read(
            &self,
            request: tonic::Request<super::MarkAgentMailReadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkAgentMailReadResponse>,
            tonic::Status,
        >;
        async fn delete_agent_mail(
            &self,
            request: tonic::Request<super::DeleteAgentMailRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteAgentMailResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct AgentMailServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> AgentMailServiceServer<T> {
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
    impl<T, B> tonic::codegen::Service<http::Request<B>> for AgentMailServiceServer<T>
    where
        T: AgentMailService,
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
                "/lobehub.v1.integration.AgentMailService/RecordAgentMail" => {
                    #[allow(non_camel_case_types)]
                    struct RecordAgentMailSvc<T: AgentMailService>(pub Arc<T>);
                    impl<
                        T: AgentMailService,
                    > tonic::server::UnaryService<super::RecordAgentMailRequest>
                    for RecordAgentMailSvc<T> {
                        type Response = super::RecordAgentMailResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RecordAgentMailRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentMailService>::record_agent_mail(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RecordAgentMailSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentMailService/GetAgentMail" => {
                    #[allow(non_camel_case_types)]
                    struct GetAgentMailSvc<T: AgentMailService>(pub Arc<T>);
                    impl<
                        T: AgentMailService,
                    > tonic::server::UnaryService<super::GetAgentMailRequest>
                    for GetAgentMailSvc<T> {
                        type Response = super::GetAgentMailResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetAgentMailRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentMailService>::get_agent_mail(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetAgentMailSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentMailService/ListAgentMails" => {
                    #[allow(non_camel_case_types)]
                    struct ListAgentMailsSvc<T: AgentMailService>(pub Arc<T>);
                    impl<
                        T: AgentMailService,
                    > tonic::server::UnaryService<super::ListAgentMailsRequest>
                    for ListAgentMailsSvc<T> {
                        type Response = super::ListAgentMailsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListAgentMailsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentMailService>::list_agent_mails(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListAgentMailsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentMailService/ListAgentMailThread" => {
                    #[allow(non_camel_case_types)]
                    struct ListAgentMailThreadSvc<T: AgentMailService>(pub Arc<T>);
                    impl<
                        T: AgentMailService,
                    > tonic::server::UnaryService<super::ListAgentMailThreadRequest>
                    for ListAgentMailThreadSvc<T> {
                        type Response = super::ListAgentMailThreadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListAgentMailThreadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentMailService>::list_agent_mail_thread(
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
                        let method = ListAgentMailThreadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentMailService/ListAgentMailboxes" => {
                    #[allow(non_camel_case_types)]
                    struct ListAgentMailboxesSvc<T: AgentMailService>(pub Arc<T>);
                    impl<
                        T: AgentMailService,
                    > tonic::server::UnaryService<super::ListAgentMailboxesRequest>
                    for ListAgentMailboxesSvc<T> {
                        type Response = super::ListAgentMailboxesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListAgentMailboxesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentMailService>::list_agent_mailboxes(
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
                        let method = ListAgentMailboxesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentMailService/MarkAgentMailRead" => {
                    #[allow(non_camel_case_types)]
                    struct MarkAgentMailReadSvc<T: AgentMailService>(pub Arc<T>);
                    impl<
                        T: AgentMailService,
                    > tonic::server::UnaryService<super::MarkAgentMailReadRequest>
                    for MarkAgentMailReadSvc<T> {
                        type Response = super::MarkAgentMailReadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MarkAgentMailReadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentMailService>::mark_agent_mail_read(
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
                        let method = MarkAgentMailReadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentMailService/DeleteAgentMail" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteAgentMailSvc<T: AgentMailService>(pub Arc<T>);
                    impl<
                        T: AgentMailService,
                    > tonic::server::UnaryService<super::DeleteAgentMailRequest>
                    for DeleteAgentMailSvc<T> {
                        type Response = super::DeleteAgentMailResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteAgentMailRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentMailService>::delete_agent_mail(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteAgentMailSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for AgentMailServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.AgentMailService";
    impl<T> tonic::server::NamedService for AgentMailServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod integration_service_client {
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
    pub struct IntegrationServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl IntegrationServiceClient<tonic::transport::Channel> {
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
    impl<T> IntegrationServiceClient<T>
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
        ) -> IntegrationServiceClient<InterceptedService<T, F>>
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
            IntegrationServiceClient::new(InterceptedService::new(inner, interceptor))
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
    }
}
/// Generated server implementations.
pub mod integration_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with IntegrationServiceServer.
    #[async_trait]
    pub trait IntegrationService: std::marker::Send + std::marker::Sync + 'static {}
    #[derive(Debug)]
    pub struct IntegrationServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> IntegrationServiceServer<T> {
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
    impl<T, B> tonic::codegen::Service<http::Request<B>> for IntegrationServiceServer<T>
    where
        T: IntegrationService,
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
    impl<T> Clone for IntegrationServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.IntegrationService";
    impl<T> tonic::server::NamedService for IntegrationServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod agent_inbox_service_client {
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
    pub struct AgentInboxServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl AgentInboxServiceClient<tonic::transport::Channel> {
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
    impl<T> AgentInboxServiceClient<T>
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
        ) -> AgentInboxServiceClient<InterceptedService<T, F>>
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
            AgentInboxServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn deliver_inbox_message(
            &mut self,
            request: impl tonic::IntoRequest<super::DeliverInboxMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeliverInboxMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/DeliverInboxMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "DeliverInboxMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_inbox_message(
            &mut self,
            request: impl tonic::IntoRequest<super::GetInboxMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInboxMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/GetInboxMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "GetInboxMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_inbox_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::ListInboxMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInboxMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/ListInboxMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "ListInboxMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_inbox_message(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateInboxMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateInboxMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/UpdateInboxMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "UpdateInboxMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_inbox_message(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteInboxMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteInboxMessageResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/DeleteInboxMessage",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "DeleteInboxMessage",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn mark_inbox_messages_read(
            &mut self,
            request: impl tonic::IntoRequest<super::MarkInboxMessagesReadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkInboxMessagesReadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/MarkInboxMessagesRead",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "MarkInboxMessagesRead",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn mark_agent_inbox_read(
            &mut self,
            request: impl tonic::IntoRequest<super::MarkAgentInboxReadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkAgentInboxReadResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/MarkAgentInboxRead",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "MarkAgentInboxRead",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn count_unread_inbox_messages(
            &mut self,
            request: impl tonic::IntoRequest<super::CountUnreadInboxMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CountUnreadInboxMessagesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/CountUnreadInboxMessages",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "CountUnreadInboxMessages",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_inbox_entry(
            &mut self,
            request: impl tonic::IntoRequest<super::GetInboxEntryRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInboxEntryResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/GetInboxEntry",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "GetInboxEntry",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_inbox_entries(
            &mut self,
            request: impl tonic::IntoRequest<super::ListInboxEntriesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInboxEntriesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/ListInboxEntries",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "ListInboxEntries",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn claim_inbox_wake(
            &mut self,
            request: impl tonic::IntoRequest<super::ClaimInboxWakeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ClaimInboxWakeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/ClaimInboxWake",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "ClaimInboxWake",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn release_inbox_wake(
            &mut self,
            request: impl tonic::IntoRequest<super::ReleaseInboxWakeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReleaseInboxWakeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/ReleaseInboxWake",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "ReleaseInboxWake",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn mark_inbox_woken(
            &mut self,
            request: impl tonic::IntoRequest<super::MarkInboxWokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkInboxWokenResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/MarkInboxWoken",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "MarkInboxWoken",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn claim_inbox_digest(
            &mut self,
            request: impl tonic::IntoRequest<super::ClaimInboxDigestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ClaimInboxDigestResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/ClaimInboxDigest",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "ClaimInboxDigest",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn check_inbox_wake_quota(
            &mut self,
            request: impl tonic::IntoRequest<super::CheckInboxWakeQuotaRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CheckInboxWakeQuotaResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/CheckInboxWakeQuota",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "CheckInboxWakeQuota",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn mark_inbox_wait_consumed(
            &mut self,
            request: impl tonic::IntoRequest<super::MarkInboxWaitConsumedRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkInboxWaitConsumedResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentInboxService/MarkInboxWaitConsumed",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentInboxService",
                        "MarkInboxWaitConsumed",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod agent_inbox_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with AgentInboxServiceServer.
    #[async_trait]
    pub trait AgentInboxService: std::marker::Send + std::marker::Sync + 'static {
        async fn deliver_inbox_message(
            &self,
            request: tonic::Request<super::DeliverInboxMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeliverInboxMessageResponse>,
            tonic::Status,
        >;
        async fn get_inbox_message(
            &self,
            request: tonic::Request<super::GetInboxMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInboxMessageResponse>,
            tonic::Status,
        >;
        async fn list_inbox_messages(
            &self,
            request: tonic::Request<super::ListInboxMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInboxMessagesResponse>,
            tonic::Status,
        >;
        async fn update_inbox_message(
            &self,
            request: tonic::Request<super::UpdateInboxMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateInboxMessageResponse>,
            tonic::Status,
        >;
        async fn delete_inbox_message(
            &self,
            request: tonic::Request<super::DeleteInboxMessageRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteInboxMessageResponse>,
            tonic::Status,
        >;
        async fn mark_inbox_messages_read(
            &self,
            request: tonic::Request<super::MarkInboxMessagesReadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkInboxMessagesReadResponse>,
            tonic::Status,
        >;
        async fn mark_agent_inbox_read(
            &self,
            request: tonic::Request<super::MarkAgentInboxReadRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkAgentInboxReadResponse>,
            tonic::Status,
        >;
        async fn count_unread_inbox_messages(
            &self,
            request: tonic::Request<super::CountUnreadInboxMessagesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CountUnreadInboxMessagesResponse>,
            tonic::Status,
        >;
        async fn get_inbox_entry(
            &self,
            request: tonic::Request<super::GetInboxEntryRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInboxEntryResponse>,
            tonic::Status,
        >;
        async fn list_inbox_entries(
            &self,
            request: tonic::Request<super::ListInboxEntriesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInboxEntriesResponse>,
            tonic::Status,
        >;
        async fn claim_inbox_wake(
            &self,
            request: tonic::Request<super::ClaimInboxWakeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ClaimInboxWakeResponse>,
            tonic::Status,
        >;
        async fn release_inbox_wake(
            &self,
            request: tonic::Request<super::ReleaseInboxWakeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReleaseInboxWakeResponse>,
            tonic::Status,
        >;
        async fn mark_inbox_woken(
            &self,
            request: tonic::Request<super::MarkInboxWokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkInboxWokenResponse>,
            tonic::Status,
        >;
        async fn claim_inbox_digest(
            &self,
            request: tonic::Request<super::ClaimInboxDigestRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ClaimInboxDigestResponse>,
            tonic::Status,
        >;
        async fn check_inbox_wake_quota(
            &self,
            request: tonic::Request<super::CheckInboxWakeQuotaRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CheckInboxWakeQuotaResponse>,
            tonic::Status,
        >;
        async fn mark_inbox_wait_consumed(
            &self,
            request: tonic::Request<super::MarkInboxWaitConsumedRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkInboxWaitConsumedResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct AgentInboxServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> AgentInboxServiceServer<T> {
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
    impl<T, B> tonic::codegen::Service<http::Request<B>> for AgentInboxServiceServer<T>
    where
        T: AgentInboxService,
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
                "/lobehub.v1.integration.AgentInboxService/DeliverInboxMessage" => {
                    #[allow(non_camel_case_types)]
                    struct DeliverInboxMessageSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::DeliverInboxMessageRequest>
                    for DeliverInboxMessageSvc<T> {
                        type Response = super::DeliverInboxMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeliverInboxMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::deliver_inbox_message(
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
                        let method = DeliverInboxMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/GetInboxMessage" => {
                    #[allow(non_camel_case_types)]
                    struct GetInboxMessageSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::GetInboxMessageRequest>
                    for GetInboxMessageSvc<T> {
                        type Response = super::GetInboxMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetInboxMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::get_inbox_message(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetInboxMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/ListInboxMessages" => {
                    #[allow(non_camel_case_types)]
                    struct ListInboxMessagesSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::ListInboxMessagesRequest>
                    for ListInboxMessagesSvc<T> {
                        type Response = super::ListInboxMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListInboxMessagesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::list_inbox_messages(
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
                        let method = ListInboxMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/UpdateInboxMessage" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateInboxMessageSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::UpdateInboxMessageRequest>
                    for UpdateInboxMessageSvc<T> {
                        type Response = super::UpdateInboxMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateInboxMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::update_inbox_message(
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
                        let method = UpdateInboxMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/DeleteInboxMessage" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteInboxMessageSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::DeleteInboxMessageRequest>
                    for DeleteInboxMessageSvc<T> {
                        type Response = super::DeleteInboxMessageResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteInboxMessageRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::delete_inbox_message(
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
                        let method = DeleteInboxMessageSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/MarkInboxMessagesRead" => {
                    #[allow(non_camel_case_types)]
                    struct MarkInboxMessagesReadSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::MarkInboxMessagesReadRequest>
                    for MarkInboxMessagesReadSvc<T> {
                        type Response = super::MarkInboxMessagesReadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MarkInboxMessagesReadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::mark_inbox_messages_read(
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
                        let method = MarkInboxMessagesReadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/MarkAgentInboxRead" => {
                    #[allow(non_camel_case_types)]
                    struct MarkAgentInboxReadSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::MarkAgentInboxReadRequest>
                    for MarkAgentInboxReadSvc<T> {
                        type Response = super::MarkAgentInboxReadResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MarkAgentInboxReadRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::mark_agent_inbox_read(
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
                        let method = MarkAgentInboxReadSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/CountUnreadInboxMessages" => {
                    #[allow(non_camel_case_types)]
                    struct CountUnreadInboxMessagesSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::CountUnreadInboxMessagesRequest>
                    for CountUnreadInboxMessagesSvc<T> {
                        type Response = super::CountUnreadInboxMessagesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::CountUnreadInboxMessagesRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::count_unread_inbox_messages(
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
                        let method = CountUnreadInboxMessagesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/GetInboxEntry" => {
                    #[allow(non_camel_case_types)]
                    struct GetInboxEntrySvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::GetInboxEntryRequest>
                    for GetInboxEntrySvc<T> {
                        type Response = super::GetInboxEntryResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetInboxEntryRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::get_inbox_entry(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetInboxEntrySvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/ListInboxEntries" => {
                    #[allow(non_camel_case_types)]
                    struct ListInboxEntriesSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::ListInboxEntriesRequest>
                    for ListInboxEntriesSvc<T> {
                        type Response = super::ListInboxEntriesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListInboxEntriesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::list_inbox_entries(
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
                        let method = ListInboxEntriesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/ClaimInboxWake" => {
                    #[allow(non_camel_case_types)]
                    struct ClaimInboxWakeSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::ClaimInboxWakeRequest>
                    for ClaimInboxWakeSvc<T> {
                        type Response = super::ClaimInboxWakeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ClaimInboxWakeRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::claim_inbox_wake(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ClaimInboxWakeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/ReleaseInboxWake" => {
                    #[allow(non_camel_case_types)]
                    struct ReleaseInboxWakeSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::ReleaseInboxWakeRequest>
                    for ReleaseInboxWakeSvc<T> {
                        type Response = super::ReleaseInboxWakeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ReleaseInboxWakeRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::release_inbox_wake(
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
                        let method = ReleaseInboxWakeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/MarkInboxWoken" => {
                    #[allow(non_camel_case_types)]
                    struct MarkInboxWokenSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::MarkInboxWokenRequest>
                    for MarkInboxWokenSvc<T> {
                        type Response = super::MarkInboxWokenResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MarkInboxWokenRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::mark_inbox_woken(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = MarkInboxWokenSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/ClaimInboxDigest" => {
                    #[allow(non_camel_case_types)]
                    struct ClaimInboxDigestSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::ClaimInboxDigestRequest>
                    for ClaimInboxDigestSvc<T> {
                        type Response = super::ClaimInboxDigestResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ClaimInboxDigestRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::claim_inbox_digest(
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
                        let method = ClaimInboxDigestSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/CheckInboxWakeQuota" => {
                    #[allow(non_camel_case_types)]
                    struct CheckInboxWakeQuotaSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::CheckInboxWakeQuotaRequest>
                    for CheckInboxWakeQuotaSvc<T> {
                        type Response = super::CheckInboxWakeQuotaResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CheckInboxWakeQuotaRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::check_inbox_wake_quota(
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
                        let method = CheckInboxWakeQuotaSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentInboxService/MarkInboxWaitConsumed" => {
                    #[allow(non_camel_case_types)]
                    struct MarkInboxWaitConsumedSvc<T: AgentInboxService>(pub Arc<T>);
                    impl<
                        T: AgentInboxService,
                    > tonic::server::UnaryService<super::MarkInboxWaitConsumedRequest>
                    for MarkInboxWaitConsumedSvc<T> {
                        type Response = super::MarkInboxWaitConsumedResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MarkInboxWaitConsumedRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentInboxService>::mark_inbox_wait_consumed(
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
                        let method = MarkInboxWaitConsumedSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for AgentInboxServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.AgentInboxService";
    impl<T> tonic::server::NamedService for AgentInboxServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod agent_bot_provider_service_client {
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
    pub struct AgentBotProviderServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl AgentBotProviderServiceClient<tonic::transport::Channel> {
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
    impl<T> AgentBotProviderServiceClient<T>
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
        ) -> AgentBotProviderServiceClient<InterceptedService<T, F>>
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
            AgentBotProviderServiceClient::new(
                InterceptedService::new(inner, interceptor),
            )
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
        pub async fn create_bot_provider(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateBotProviderResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentBotProviderService/CreateBotProvider",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentBotProviderService",
                        "CreateBotProvider",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_bot_provider(
            &mut self,
            request: impl tonic::IntoRequest<super::GetBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetBotProviderResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentBotProviderService/GetBotProvider",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentBotProviderService",
                        "GetBotProvider",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_bot_providers(
            &mut self,
            request: impl tonic::IntoRequest<super::ListBotProvidersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListBotProvidersResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentBotProviderService/ListBotProviders",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentBotProviderService",
                        "ListBotProviders",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_bot_provider(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateBotProviderResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentBotProviderService/UpdateBotProvider",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentBotProviderService",
                        "UpdateBotProvider",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_bot_provider(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteBotProviderResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentBotProviderService/DeleteBotProvider",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentBotProviderService",
                        "DeleteBotProvider",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn mark_bot_provider_active(
            &mut self,
            request: impl tonic::IntoRequest<super::MarkBotProviderActiveRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkBotProviderActiveResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.AgentBotProviderService/MarkBotProviderActive",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.AgentBotProviderService",
                        "MarkBotProviderActive",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod agent_bot_provider_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with AgentBotProviderServiceServer.
    #[async_trait]
    pub trait AgentBotProviderService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_bot_provider(
            &self,
            request: tonic::Request<super::CreateBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateBotProviderResponse>,
            tonic::Status,
        >;
        async fn get_bot_provider(
            &self,
            request: tonic::Request<super::GetBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetBotProviderResponse>,
            tonic::Status,
        >;
        async fn list_bot_providers(
            &self,
            request: tonic::Request<super::ListBotProvidersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListBotProvidersResponse>,
            tonic::Status,
        >;
        async fn update_bot_provider(
            &self,
            request: tonic::Request<super::UpdateBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateBotProviderResponse>,
            tonic::Status,
        >;
        async fn delete_bot_provider(
            &self,
            request: tonic::Request<super::DeleteBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteBotProviderResponse>,
            tonic::Status,
        >;
        async fn mark_bot_provider_active(
            &self,
            request: tonic::Request<super::MarkBotProviderActiveRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MarkBotProviderActiveResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct AgentBotProviderServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> AgentBotProviderServiceServer<T> {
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
    for AgentBotProviderServiceServer<T>
    where
        T: AgentBotProviderService,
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
                "/lobehub.v1.integration.AgentBotProviderService/CreateBotProvider" => {
                    #[allow(non_camel_case_types)]
                    struct CreateBotProviderSvc<T: AgentBotProviderService>(pub Arc<T>);
                    impl<
                        T: AgentBotProviderService,
                    > tonic::server::UnaryService<super::CreateBotProviderRequest>
                    for CreateBotProviderSvc<T> {
                        type Response = super::CreateBotProviderResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateBotProviderRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentBotProviderService>::create_bot_provider(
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
                        let method = CreateBotProviderSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentBotProviderService/GetBotProvider" => {
                    #[allow(non_camel_case_types)]
                    struct GetBotProviderSvc<T: AgentBotProviderService>(pub Arc<T>);
                    impl<
                        T: AgentBotProviderService,
                    > tonic::server::UnaryService<super::GetBotProviderRequest>
                    for GetBotProviderSvc<T> {
                        type Response = super::GetBotProviderResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetBotProviderRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentBotProviderService>::get_bot_provider(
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
                        let method = GetBotProviderSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentBotProviderService/ListBotProviders" => {
                    #[allow(non_camel_case_types)]
                    struct ListBotProvidersSvc<T: AgentBotProviderService>(pub Arc<T>);
                    impl<
                        T: AgentBotProviderService,
                    > tonic::server::UnaryService<super::ListBotProvidersRequest>
                    for ListBotProvidersSvc<T> {
                        type Response = super::ListBotProvidersResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListBotProvidersRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentBotProviderService>::list_bot_providers(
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
                        let method = ListBotProvidersSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentBotProviderService/UpdateBotProvider" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateBotProviderSvc<T: AgentBotProviderService>(pub Arc<T>);
                    impl<
                        T: AgentBotProviderService,
                    > tonic::server::UnaryService<super::UpdateBotProviderRequest>
                    for UpdateBotProviderSvc<T> {
                        type Response = super::UpdateBotProviderResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateBotProviderRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentBotProviderService>::update_bot_provider(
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
                        let method = UpdateBotProviderSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentBotProviderService/DeleteBotProvider" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteBotProviderSvc<T: AgentBotProviderService>(pub Arc<T>);
                    impl<
                        T: AgentBotProviderService,
                    > tonic::server::UnaryService<super::DeleteBotProviderRequest>
                    for DeleteBotProviderSvc<T> {
                        type Response = super::DeleteBotProviderResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteBotProviderRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentBotProviderService>::delete_bot_provider(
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
                        let method = DeleteBotProviderSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.AgentBotProviderService/MarkBotProviderActive" => {
                    #[allow(non_camel_case_types)]
                    struct MarkBotProviderActiveSvc<T: AgentBotProviderService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: AgentBotProviderService,
                    > tonic::server::UnaryService<super::MarkBotProviderActiveRequest>
                    for MarkBotProviderActiveSvc<T> {
                        type Response = super::MarkBotProviderActiveResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MarkBotProviderActiveRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as AgentBotProviderService>::mark_bot_provider_active(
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
                        let method = MarkBotProviderActiveSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for AgentBotProviderServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.AgentBotProviderService";
    impl<T> tonic::server::NamedService for AgentBotProviderServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod system_bot_provider_service_client {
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
    pub struct SystemBotProviderServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl SystemBotProviderServiceClient<tonic::transport::Channel> {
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
    impl<T> SystemBotProviderServiceClient<T>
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
        ) -> SystemBotProviderServiceClient<InterceptedService<T, F>>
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
            SystemBotProviderServiceClient::new(
                InterceptedService::new(inner, interceptor),
            )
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
        pub async fn upsert_system_bot_provider(
            &mut self,
            request: impl tonic::IntoRequest<super::UpsertSystemBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpsertSystemBotProviderResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SystemBotProviderService/UpsertSystemBotProvider",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SystemBotProviderService",
                        "UpsertSystemBotProvider",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_system_bot_provider(
            &mut self,
            request: impl tonic::IntoRequest<super::GetSystemBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetSystemBotProviderResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SystemBotProviderService/GetSystemBotProvider",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SystemBotProviderService",
                        "GetSystemBotProvider",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_system_bot_providers(
            &mut self,
            request: impl tonic::IntoRequest<super::ListSystemBotProvidersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListSystemBotProvidersResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SystemBotProviderService/ListSystemBotProviders",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SystemBotProviderService",
                        "ListSystemBotProviders",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_system_bot_provider(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateSystemBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateSystemBotProviderResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SystemBotProviderService/UpdateSystemBotProvider",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SystemBotProviderService",
                        "UpdateSystemBotProvider",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn set_system_bot_provider_enabled(
            &mut self,
            request: impl tonic::IntoRequest<super::SetSystemBotProviderEnabledRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SetSystemBotProviderEnabledResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SystemBotProviderService/SetSystemBotProviderEnabled",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SystemBotProviderService",
                        "SetSystemBotProviderEnabled",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_system_bot_provider(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteSystemBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteSystemBotProviderResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SystemBotProviderService/DeleteSystemBotProvider",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SystemBotProviderService",
                        "DeleteSystemBotProvider",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod system_bot_provider_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with SystemBotProviderServiceServer.
    #[async_trait]
    pub trait SystemBotProviderService: std::marker::Send + std::marker::Sync + 'static {
        async fn upsert_system_bot_provider(
            &self,
            request: tonic::Request<super::UpsertSystemBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpsertSystemBotProviderResponse>,
            tonic::Status,
        >;
        async fn get_system_bot_provider(
            &self,
            request: tonic::Request<super::GetSystemBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetSystemBotProviderResponse>,
            tonic::Status,
        >;
        async fn list_system_bot_providers(
            &self,
            request: tonic::Request<super::ListSystemBotProvidersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListSystemBotProvidersResponse>,
            tonic::Status,
        >;
        async fn update_system_bot_provider(
            &self,
            request: tonic::Request<super::UpdateSystemBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateSystemBotProviderResponse>,
            tonic::Status,
        >;
        async fn set_system_bot_provider_enabled(
            &self,
            request: tonic::Request<super::SetSystemBotProviderEnabledRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SetSystemBotProviderEnabledResponse>,
            tonic::Status,
        >;
        async fn delete_system_bot_provider(
            &self,
            request: tonic::Request<super::DeleteSystemBotProviderRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteSystemBotProviderResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct SystemBotProviderServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> SystemBotProviderServiceServer<T> {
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
    for SystemBotProviderServiceServer<T>
    where
        T: SystemBotProviderService,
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
                "/lobehub.v1.integration.SystemBotProviderService/UpsertSystemBotProvider" => {
                    #[allow(non_camel_case_types)]
                    struct UpsertSystemBotProviderSvc<T: SystemBotProviderService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: SystemBotProviderService,
                    > tonic::server::UnaryService<super::UpsertSystemBotProviderRequest>
                    for UpsertSystemBotProviderSvc<T> {
                        type Response = super::UpsertSystemBotProviderResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpsertSystemBotProviderRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SystemBotProviderService>::upsert_system_bot_provider(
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
                        let method = UpsertSystemBotProviderSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SystemBotProviderService/GetSystemBotProvider" => {
                    #[allow(non_camel_case_types)]
                    struct GetSystemBotProviderSvc<T: SystemBotProviderService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: SystemBotProviderService,
                    > tonic::server::UnaryService<super::GetSystemBotProviderRequest>
                    for GetSystemBotProviderSvc<T> {
                        type Response = super::GetSystemBotProviderResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetSystemBotProviderRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SystemBotProviderService>::get_system_bot_provider(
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
                        let method = GetSystemBotProviderSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SystemBotProviderService/ListSystemBotProviders" => {
                    #[allow(non_camel_case_types)]
                    struct ListSystemBotProvidersSvc<T: SystemBotProviderService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: SystemBotProviderService,
                    > tonic::server::UnaryService<super::ListSystemBotProvidersRequest>
                    for ListSystemBotProvidersSvc<T> {
                        type Response = super::ListSystemBotProvidersResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListSystemBotProvidersRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SystemBotProviderService>::list_system_bot_providers(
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
                        let method = ListSystemBotProvidersSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SystemBotProviderService/UpdateSystemBotProvider" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateSystemBotProviderSvc<T: SystemBotProviderService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: SystemBotProviderService,
                    > tonic::server::UnaryService<super::UpdateSystemBotProviderRequest>
                    for UpdateSystemBotProviderSvc<T> {
                        type Response = super::UpdateSystemBotProviderResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpdateSystemBotProviderRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SystemBotProviderService>::update_system_bot_provider(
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
                        let method = UpdateSystemBotProviderSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SystemBotProviderService/SetSystemBotProviderEnabled" => {
                    #[allow(non_camel_case_types)]
                    struct SetSystemBotProviderEnabledSvc<T: SystemBotProviderService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: SystemBotProviderService,
                    > tonic::server::UnaryService<
                        super::SetSystemBotProviderEnabledRequest,
                    > for SetSystemBotProviderEnabledSvc<T> {
                        type Response = super::SetSystemBotProviderEnabledResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::SetSystemBotProviderEnabledRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SystemBotProviderService>::set_system_bot_provider_enabled(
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
                        let method = SetSystemBotProviderEnabledSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SystemBotProviderService/DeleteSystemBotProvider" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteSystemBotProviderSvc<T: SystemBotProviderService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: SystemBotProviderService,
                    > tonic::server::UnaryService<super::DeleteSystemBotProviderRequest>
                    for DeleteSystemBotProviderSvc<T> {
                        type Response = super::DeleteSystemBotProviderResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::DeleteSystemBotProviderRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SystemBotProviderService>::delete_system_bot_provider(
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
                        let method = DeleteSystemBotProviderSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for SystemBotProviderServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.SystemBotProviderService";
    impl<T> tonic::server::NamedService for SystemBotProviderServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod connector_service_client {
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
    pub struct ConnectorServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ConnectorServiceClient<tonic::transport::Channel> {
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
    impl<T> ConnectorServiceClient<T>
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
        ) -> ConnectorServiceClient<InterceptedService<T, F>>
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
            ConnectorServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn create_connector(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateConnectorRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateConnectorResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/CreateConnector",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "CreateConnector",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_connector(
            &mut self,
            request: impl tonic::IntoRequest<super::GetConnectorRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/GetConnector",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "GetConnector",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_connectors(
            &mut self,
            request: impl tonic::IntoRequest<super::ListConnectorsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConnectorsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/ListConnectors",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "ListConnectors",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_connector(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateConnectorRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/UpdateConnector",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "UpdateConnector",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_connector_status(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateConnectorStatusRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorStatusResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/UpdateConnectorStatus",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "UpdateConnectorStatus",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_connector(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteConnectorRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteConnectorResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/DeleteConnector",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "DeleteConnector",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn bind_connector_agent(
            &mut self,
            request: impl tonic::IntoRequest<super::BindConnectorAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BindConnectorAgentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/BindConnectorAgent",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "BindConnectorAgent",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn unbind_connector_agent(
            &mut self,
            request: impl tonic::IntoRequest<super::UnbindConnectorAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnbindConnectorAgentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/UnbindConnectorAgent",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "UnbindConnectorAgent",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn copy_connector_to_agent(
            &mut self,
            request: impl tonic::IntoRequest<super::CopyConnectorToAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CopyConnectorToAgentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/CopyConnectorToAgent",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "CopyConnectorToAgent",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn mount_connector_to_agent(
            &mut self,
            request: impl tonic::IntoRequest<super::MountConnectorToAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MountConnectorToAgentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/MountConnectorToAgent",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "MountConnectorToAgent",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn unmount_connector_from_agent(
            &mut self,
            request: impl tonic::IntoRequest<super::UnmountConnectorFromAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnmountConnectorFromAgentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/UnmountConnectorFromAgent",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "UnmountConnectorFromAgent",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_connector_manage_policy(
            &mut self,
            request: impl tonic::IntoRequest<super::GetConnectorManagePolicyRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorManagePolicyResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/GetConnectorManagePolicy",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "GetConnectorManagePolicy",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_connector_manage_policy(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateConnectorManagePolicyRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorManagePolicyResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorService/UpdateConnectorManagePolicy",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorService",
                        "UpdateConnectorManagePolicy",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod connector_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ConnectorServiceServer.
    #[async_trait]
    pub trait ConnectorService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_connector(
            &self,
            request: tonic::Request<super::CreateConnectorRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateConnectorResponse>,
            tonic::Status,
        >;
        async fn get_connector(
            &self,
            request: tonic::Request<super::GetConnectorRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorResponse>,
            tonic::Status,
        >;
        async fn list_connectors(
            &self,
            request: tonic::Request<super::ListConnectorsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConnectorsResponse>,
            tonic::Status,
        >;
        async fn update_connector(
            &self,
            request: tonic::Request<super::UpdateConnectorRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorResponse>,
            tonic::Status,
        >;
        async fn update_connector_status(
            &self,
            request: tonic::Request<super::UpdateConnectorStatusRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorStatusResponse>,
            tonic::Status,
        >;
        async fn delete_connector(
            &self,
            request: tonic::Request<super::DeleteConnectorRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteConnectorResponse>,
            tonic::Status,
        >;
        async fn bind_connector_agent(
            &self,
            request: tonic::Request<super::BindConnectorAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BindConnectorAgentResponse>,
            tonic::Status,
        >;
        async fn unbind_connector_agent(
            &self,
            request: tonic::Request<super::UnbindConnectorAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnbindConnectorAgentResponse>,
            tonic::Status,
        >;
        async fn copy_connector_to_agent(
            &self,
            request: tonic::Request<super::CopyConnectorToAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CopyConnectorToAgentResponse>,
            tonic::Status,
        >;
        async fn mount_connector_to_agent(
            &self,
            request: tonic::Request<super::MountConnectorToAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MountConnectorToAgentResponse>,
            tonic::Status,
        >;
        async fn unmount_connector_from_agent(
            &self,
            request: tonic::Request<super::UnmountConnectorFromAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnmountConnectorFromAgentResponse>,
            tonic::Status,
        >;
        async fn get_connector_manage_policy(
            &self,
            request: tonic::Request<super::GetConnectorManagePolicyRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorManagePolicyResponse>,
            tonic::Status,
        >;
        async fn update_connector_manage_policy(
            &self,
            request: tonic::Request<super::UpdateConnectorManagePolicyRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorManagePolicyResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ConnectorServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ConnectorServiceServer<T> {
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
    impl<T, B> tonic::codegen::Service<http::Request<B>> for ConnectorServiceServer<T>
    where
        T: ConnectorService,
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
                "/lobehub.v1.integration.ConnectorService/CreateConnector" => {
                    #[allow(non_camel_case_types)]
                    struct CreateConnectorSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::CreateConnectorRequest>
                    for CreateConnectorSvc<T> {
                        type Response = super::CreateConnectorResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateConnectorRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::create_connector(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateConnectorSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/GetConnector" => {
                    #[allow(non_camel_case_types)]
                    struct GetConnectorSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::GetConnectorRequest>
                    for GetConnectorSvc<T> {
                        type Response = super::GetConnectorResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetConnectorRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::get_connector(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetConnectorSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/ListConnectors" => {
                    #[allow(non_camel_case_types)]
                    struct ListConnectorsSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::ListConnectorsRequest>
                    for ListConnectorsSvc<T> {
                        type Response = super::ListConnectorsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListConnectorsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::list_connectors(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListConnectorsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/UpdateConnector" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateConnectorSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::UpdateConnectorRequest>
                    for UpdateConnectorSvc<T> {
                        type Response = super::UpdateConnectorResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateConnectorRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::update_connector(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateConnectorSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/UpdateConnectorStatus" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateConnectorStatusSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::UpdateConnectorStatusRequest>
                    for UpdateConnectorStatusSvc<T> {
                        type Response = super::UpdateConnectorStatusResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateConnectorStatusRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::update_connector_status(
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
                        let method = UpdateConnectorStatusSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/DeleteConnector" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteConnectorSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::DeleteConnectorRequest>
                    for DeleteConnectorSvc<T> {
                        type Response = super::DeleteConnectorResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteConnectorRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::delete_connector(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteConnectorSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/BindConnectorAgent" => {
                    #[allow(non_camel_case_types)]
                    struct BindConnectorAgentSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::BindConnectorAgentRequest>
                    for BindConnectorAgentSvc<T> {
                        type Response = super::BindConnectorAgentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::BindConnectorAgentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::bind_connector_agent(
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
                        let method = BindConnectorAgentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/UnbindConnectorAgent" => {
                    #[allow(non_camel_case_types)]
                    struct UnbindConnectorAgentSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::UnbindConnectorAgentRequest>
                    for UnbindConnectorAgentSvc<T> {
                        type Response = super::UnbindConnectorAgentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UnbindConnectorAgentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::unbind_connector_agent(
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
                        let method = UnbindConnectorAgentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/CopyConnectorToAgent" => {
                    #[allow(non_camel_case_types)]
                    struct CopyConnectorToAgentSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::CopyConnectorToAgentRequest>
                    for CopyConnectorToAgentSvc<T> {
                        type Response = super::CopyConnectorToAgentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CopyConnectorToAgentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::copy_connector_to_agent(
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
                        let method = CopyConnectorToAgentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/MountConnectorToAgent" => {
                    #[allow(non_camel_case_types)]
                    struct MountConnectorToAgentSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::MountConnectorToAgentRequest>
                    for MountConnectorToAgentSvc<T> {
                        type Response = super::MountConnectorToAgentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MountConnectorToAgentRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::mount_connector_to_agent(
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
                        let method = MountConnectorToAgentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/UnmountConnectorFromAgent" => {
                    #[allow(non_camel_case_types)]
                    struct UnmountConnectorFromAgentSvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<
                        super::UnmountConnectorFromAgentRequest,
                    > for UnmountConnectorFromAgentSvc<T> {
                        type Response = super::UnmountConnectorFromAgentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UnmountConnectorFromAgentRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::unmount_connector_from_agent(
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
                        let method = UnmountConnectorFromAgentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/GetConnectorManagePolicy" => {
                    #[allow(non_camel_case_types)]
                    struct GetConnectorManagePolicySvc<T: ConnectorService>(pub Arc<T>);
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<super::GetConnectorManagePolicyRequest>
                    for GetConnectorManagePolicySvc<T> {
                        type Response = super::GetConnectorManagePolicyResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::GetConnectorManagePolicyRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::get_connector_manage_policy(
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
                        let method = GetConnectorManagePolicySvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorService/UpdateConnectorManagePolicy" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateConnectorManagePolicySvc<T: ConnectorService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorService,
                    > tonic::server::UnaryService<
                        super::UpdateConnectorManagePolicyRequest,
                    > for UpdateConnectorManagePolicySvc<T> {
                        type Response = super::UpdateConnectorManagePolicyResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpdateConnectorManagePolicyRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorService>::update_connector_manage_policy(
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
                        let method = UpdateConnectorManagePolicySvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for ConnectorServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.ConnectorService";
    impl<T> tonic::server::NamedService for ConnectorServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod connector_o_auth_service_client {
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
    pub struct ConnectorOAuthServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ConnectorOAuthServiceClient<tonic::transport::Channel> {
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
    impl<T> ConnectorOAuthServiceClient<T>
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
        ) -> ConnectorOAuthServiceClient<InterceptedService<T, F>>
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
            ConnectorOAuthServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn list_connector_links(
            &mut self,
            request: impl tonic::IntoRequest<super::ListConnectorLinksRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConnectorLinksResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorOAuthService/ListConnectorLinks",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorOAuthService",
                        "ListConnectorLinks",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_connector_link(
            &mut self,
            request: impl tonic::IntoRequest<super::GetConnectorLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorLinkResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorOAuthService/GetConnectorLink",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorOAuthService",
                        "GetConnectorLink",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn apply_connector_authorization(
            &mut self,
            request: impl tonic::IntoRequest<super::ApplyConnectorAuthorizationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ApplyConnectorAuthorizationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorOAuthService/ApplyConnectorAuthorization",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorOAuthService",
                        "ApplyConnectorAuthorization",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_connector_link_credentials(
            &mut self,
            request: impl tonic::IntoRequest<
                super::UpdateConnectorLinkCredentialsRequest,
            >,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorLinkCredentialsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorOAuthService/UpdateConnectorLinkCredentials",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorOAuthService",
                        "UpdateConnectorLinkCredentials",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_connector_link_status(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateConnectorLinkStatusRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorLinkStatusResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorOAuthService/UpdateConnectorLinkStatus",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorOAuthService",
                        "UpdateConnectorLinkStatus",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn rename_connector_link(
            &mut self,
            request: impl tonic::IntoRequest<super::RenameConnectorLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RenameConnectorLinkResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorOAuthService/RenameConnectorLink",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorOAuthService",
                        "RenameConnectorLink",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn remove_connector_link(
            &mut self,
            request: impl tonic::IntoRequest<super::RemoveConnectorLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveConnectorLinkResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorOAuthService/RemoveConnectorLink",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorOAuthService",
                        "RemoveConnectorLink",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn revoke_connector_o_auth(
            &mut self,
            request: impl tonic::IntoRequest<super::RevokeConnectorOAuthRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeConnectorOAuthResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorOAuthService/RevokeConnectorOAuth",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorOAuthService",
                        "RevokeConnectorOAuth",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod connector_o_auth_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ConnectorOAuthServiceServer.
    #[async_trait]
    pub trait ConnectorOAuthService: std::marker::Send + std::marker::Sync + 'static {
        async fn list_connector_links(
            &self,
            request: tonic::Request<super::ListConnectorLinksRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConnectorLinksResponse>,
            tonic::Status,
        >;
        async fn get_connector_link(
            &self,
            request: tonic::Request<super::GetConnectorLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorLinkResponse>,
            tonic::Status,
        >;
        async fn apply_connector_authorization(
            &self,
            request: tonic::Request<super::ApplyConnectorAuthorizationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ApplyConnectorAuthorizationResponse>,
            tonic::Status,
        >;
        async fn update_connector_link_credentials(
            &self,
            request: tonic::Request<super::UpdateConnectorLinkCredentialsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorLinkCredentialsResponse>,
            tonic::Status,
        >;
        async fn update_connector_link_status(
            &self,
            request: tonic::Request<super::UpdateConnectorLinkStatusRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorLinkStatusResponse>,
            tonic::Status,
        >;
        async fn rename_connector_link(
            &self,
            request: tonic::Request<super::RenameConnectorLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RenameConnectorLinkResponse>,
            tonic::Status,
        >;
        async fn remove_connector_link(
            &self,
            request: tonic::Request<super::RemoveConnectorLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveConnectorLinkResponse>,
            tonic::Status,
        >;
        async fn revoke_connector_o_auth(
            &self,
            request: tonic::Request<super::RevokeConnectorOAuthRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeConnectorOAuthResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ConnectorOAuthServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ConnectorOAuthServiceServer<T> {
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
    for ConnectorOAuthServiceServer<T>
    where
        T: ConnectorOAuthService,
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
                "/lobehub.v1.integration.ConnectorOAuthService/ListConnectorLinks" => {
                    #[allow(non_camel_case_types)]
                    struct ListConnectorLinksSvc<T: ConnectorOAuthService>(pub Arc<T>);
                    impl<
                        T: ConnectorOAuthService,
                    > tonic::server::UnaryService<super::ListConnectorLinksRequest>
                    for ListConnectorLinksSvc<T> {
                        type Response = super::ListConnectorLinksResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListConnectorLinksRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorOAuthService>::list_connector_links(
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
                        let method = ListConnectorLinksSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorOAuthService/GetConnectorLink" => {
                    #[allow(non_camel_case_types)]
                    struct GetConnectorLinkSvc<T: ConnectorOAuthService>(pub Arc<T>);
                    impl<
                        T: ConnectorOAuthService,
                    > tonic::server::UnaryService<super::GetConnectorLinkRequest>
                    for GetConnectorLinkSvc<T> {
                        type Response = super::GetConnectorLinkResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetConnectorLinkRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorOAuthService>::get_connector_link(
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
                        let method = GetConnectorLinkSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorOAuthService/ApplyConnectorAuthorization" => {
                    #[allow(non_camel_case_types)]
                    struct ApplyConnectorAuthorizationSvc<T: ConnectorOAuthService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorOAuthService,
                    > tonic::server::UnaryService<
                        super::ApplyConnectorAuthorizationRequest,
                    > for ApplyConnectorAuthorizationSvc<T> {
                        type Response = super::ApplyConnectorAuthorizationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ApplyConnectorAuthorizationRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorOAuthService>::apply_connector_authorization(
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
                        let method = ApplyConnectorAuthorizationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorOAuthService/UpdateConnectorLinkCredentials" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateConnectorLinkCredentialsSvc<T: ConnectorOAuthService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorOAuthService,
                    > tonic::server::UnaryService<
                        super::UpdateConnectorLinkCredentialsRequest,
                    > for UpdateConnectorLinkCredentialsSvc<T> {
                        type Response = super::UpdateConnectorLinkCredentialsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpdateConnectorLinkCredentialsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorOAuthService>::update_connector_link_credentials(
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
                        let method = UpdateConnectorLinkCredentialsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorOAuthService/UpdateConnectorLinkStatus" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateConnectorLinkStatusSvc<T: ConnectorOAuthService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorOAuthService,
                    > tonic::server::UnaryService<
                        super::UpdateConnectorLinkStatusRequest,
                    > for UpdateConnectorLinkStatusSvc<T> {
                        type Response = super::UpdateConnectorLinkStatusResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpdateConnectorLinkStatusRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorOAuthService>::update_connector_link_status(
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
                        let method = UpdateConnectorLinkStatusSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorOAuthService/RenameConnectorLink" => {
                    #[allow(non_camel_case_types)]
                    struct RenameConnectorLinkSvc<T: ConnectorOAuthService>(pub Arc<T>);
                    impl<
                        T: ConnectorOAuthService,
                    > tonic::server::UnaryService<super::RenameConnectorLinkRequest>
                    for RenameConnectorLinkSvc<T> {
                        type Response = super::RenameConnectorLinkResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RenameConnectorLinkRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorOAuthService>::rename_connector_link(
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
                        let method = RenameConnectorLinkSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorOAuthService/RemoveConnectorLink" => {
                    #[allow(non_camel_case_types)]
                    struct RemoveConnectorLinkSvc<T: ConnectorOAuthService>(pub Arc<T>);
                    impl<
                        T: ConnectorOAuthService,
                    > tonic::server::UnaryService<super::RemoveConnectorLinkRequest>
                    for RemoveConnectorLinkSvc<T> {
                        type Response = super::RemoveConnectorLinkResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RemoveConnectorLinkRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorOAuthService>::remove_connector_link(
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
                        let method = RemoveConnectorLinkSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorOAuthService/RevokeConnectorOAuth" => {
                    #[allow(non_camel_case_types)]
                    struct RevokeConnectorOAuthSvc<T: ConnectorOAuthService>(pub Arc<T>);
                    impl<
                        T: ConnectorOAuthService,
                    > tonic::server::UnaryService<super::RevokeConnectorOAuthRequest>
                    for RevokeConnectorOAuthSvc<T> {
                        type Response = super::RevokeConnectorOAuthResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RevokeConnectorOAuthRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorOAuthService>::revoke_connector_o_auth(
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
                        let method = RevokeConnectorOAuthSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for ConnectorOAuthServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.ConnectorOAuthService";
    impl<T> tonic::server::NamedService for ConnectorOAuthServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod connector_scope_service_client {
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
    pub struct ConnectorScopeServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ConnectorScopeServiceClient<tonic::transport::Channel> {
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
    impl<T> ConnectorScopeServiceClient<T>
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
        ) -> ConnectorScopeServiceClient<InterceptedService<T, F>>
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
            ConnectorScopeServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn count_private_connector_bindings(
            &mut self,
            request: impl tonic::IntoRequest<super::CountPrivateConnectorBindingsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CountPrivateConnectorBindingsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/CountPrivateConnectorBindings",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "CountPrivateConnectorBindings",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_connector_base_holders(
            &mut self,
            request: impl tonic::IntoRequest<super::ListConnectorBaseHoldersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConnectorBaseHoldersResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/ListConnectorBaseHolders",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "ListConnectorBaseHolders",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn move_connector_to_base(
            &mut self,
            request: impl tonic::IntoRequest<super::MoveConnectorToBaseRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MoveConnectorToBaseResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/MoveConnectorToBase",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "MoveConnectorToBase",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn change_connector_visibility(
            &mut self,
            request: impl tonic::IntoRequest<super::ChangeConnectorVisibilityRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ChangeConnectorVisibilityResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/ChangeConnectorVisibility",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "ChangeConnectorVisibility",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn resolve_connectors(
            &mut self,
            request: impl tonic::IntoRequest<super::ResolveConnectorsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveConnectorsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/ResolveConnectors",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "ResolveConnectors",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn resolve_connector_tool_sets(
            &mut self,
            request: impl tonic::IntoRequest<super::ResolveConnectorToolSetsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveConnectorToolSetsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/ResolveConnectorToolSets",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "ResolveConnectorToolSets",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_configurable_connectors(
            &mut self,
            request: impl tonic::IntoRequest<super::ListConfigurableConnectorsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConfigurableConnectorsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/ListConfigurableConnectors",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "ListConfigurableConnectors",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_connector_metadata_if_contains(
            &mut self,
            request: impl tonic::IntoRequest<
                super::UpdateConnectorMetadataIfContainsRequest,
            >,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorMetadataIfContainsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/UpdateConnectorMetadataIfContains",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "UpdateConnectorMetadataIfContains",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_connector_if_metadata_contains(
            &mut self,
            request: impl tonic::IntoRequest<
                super::DeleteConnectorIfMetadataContainsRequest,
            >,
        ) -> std::result::Result<
            tonic::Response<super::DeleteConnectorIfMetadataContainsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorScopeService/DeleteConnectorIfMetadataContains",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorScopeService",
                        "DeleteConnectorIfMetadataContains",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod connector_scope_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ConnectorScopeServiceServer.
    #[async_trait]
    pub trait ConnectorScopeService: std::marker::Send + std::marker::Sync + 'static {
        async fn count_private_connector_bindings(
            &self,
            request: tonic::Request<super::CountPrivateConnectorBindingsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CountPrivateConnectorBindingsResponse>,
            tonic::Status,
        >;
        async fn list_connector_base_holders(
            &self,
            request: tonic::Request<super::ListConnectorBaseHoldersRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConnectorBaseHoldersResponse>,
            tonic::Status,
        >;
        async fn move_connector_to_base(
            &self,
            request: tonic::Request<super::MoveConnectorToBaseRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MoveConnectorToBaseResponse>,
            tonic::Status,
        >;
        async fn change_connector_visibility(
            &self,
            request: tonic::Request<super::ChangeConnectorVisibilityRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ChangeConnectorVisibilityResponse>,
            tonic::Status,
        >;
        async fn resolve_connectors(
            &self,
            request: tonic::Request<super::ResolveConnectorsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveConnectorsResponse>,
            tonic::Status,
        >;
        async fn resolve_connector_tool_sets(
            &self,
            request: tonic::Request<super::ResolveConnectorToolSetsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveConnectorToolSetsResponse>,
            tonic::Status,
        >;
        async fn list_configurable_connectors(
            &self,
            request: tonic::Request<super::ListConfigurableConnectorsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConfigurableConnectorsResponse>,
            tonic::Status,
        >;
        async fn update_connector_metadata_if_contains(
            &self,
            request: tonic::Request<super::UpdateConnectorMetadataIfContainsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorMetadataIfContainsResponse>,
            tonic::Status,
        >;
        async fn delete_connector_if_metadata_contains(
            &self,
            request: tonic::Request<super::DeleteConnectorIfMetadataContainsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteConnectorIfMetadataContainsResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ConnectorScopeServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ConnectorScopeServiceServer<T> {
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
    for ConnectorScopeServiceServer<T>
    where
        T: ConnectorScopeService,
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
                "/lobehub.v1.integration.ConnectorScopeService/CountPrivateConnectorBindings" => {
                    #[allow(non_camel_case_types)]
                    struct CountPrivateConnectorBindingsSvc<T: ConnectorScopeService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<
                        super::CountPrivateConnectorBindingsRequest,
                    > for CountPrivateConnectorBindingsSvc<T> {
                        type Response = super::CountPrivateConnectorBindingsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::CountPrivateConnectorBindingsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::count_private_connector_bindings(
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
                        let method = CountPrivateConnectorBindingsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorScopeService/ListConnectorBaseHolders" => {
                    #[allow(non_camel_case_types)]
                    struct ListConnectorBaseHoldersSvc<T: ConnectorScopeService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<super::ListConnectorBaseHoldersRequest>
                    for ListConnectorBaseHoldersSvc<T> {
                        type Response = super::ListConnectorBaseHoldersResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListConnectorBaseHoldersRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::list_connector_base_holders(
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
                        let method = ListConnectorBaseHoldersSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorScopeService/MoveConnectorToBase" => {
                    #[allow(non_camel_case_types)]
                    struct MoveConnectorToBaseSvc<T: ConnectorScopeService>(pub Arc<T>);
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<super::MoveConnectorToBaseRequest>
                    for MoveConnectorToBaseSvc<T> {
                        type Response = super::MoveConnectorToBaseResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::MoveConnectorToBaseRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::move_connector_to_base(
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
                        let method = MoveConnectorToBaseSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorScopeService/ChangeConnectorVisibility" => {
                    #[allow(non_camel_case_types)]
                    struct ChangeConnectorVisibilitySvc<T: ConnectorScopeService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<
                        super::ChangeConnectorVisibilityRequest,
                    > for ChangeConnectorVisibilitySvc<T> {
                        type Response = super::ChangeConnectorVisibilityResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ChangeConnectorVisibilityRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::change_connector_visibility(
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
                        let method = ChangeConnectorVisibilitySvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorScopeService/ResolveConnectors" => {
                    #[allow(non_camel_case_types)]
                    struct ResolveConnectorsSvc<T: ConnectorScopeService>(pub Arc<T>);
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<super::ResolveConnectorsRequest>
                    for ResolveConnectorsSvc<T> {
                        type Response = super::ResolveConnectorsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ResolveConnectorsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::resolve_connectors(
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
                        let method = ResolveConnectorsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorScopeService/ResolveConnectorToolSets" => {
                    #[allow(non_camel_case_types)]
                    struct ResolveConnectorToolSetsSvc<T: ConnectorScopeService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<super::ResolveConnectorToolSetsRequest>
                    for ResolveConnectorToolSetsSvc<T> {
                        type Response = super::ResolveConnectorToolSetsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ResolveConnectorToolSetsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::resolve_connector_tool_sets(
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
                        let method = ResolveConnectorToolSetsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorScopeService/ListConfigurableConnectors" => {
                    #[allow(non_camel_case_types)]
                    struct ListConfigurableConnectorsSvc<T: ConnectorScopeService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<
                        super::ListConfigurableConnectorsRequest,
                    > for ListConfigurableConnectorsSvc<T> {
                        type Response = super::ListConfigurableConnectorsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListConfigurableConnectorsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::list_configurable_connectors(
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
                        let method = ListConfigurableConnectorsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorScopeService/UpdateConnectorMetadataIfContains" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateConnectorMetadataIfContainsSvc<
                        T: ConnectorScopeService,
                    >(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<
                        super::UpdateConnectorMetadataIfContainsRequest,
                    > for UpdateConnectorMetadataIfContainsSvc<T> {
                        type Response = super::UpdateConnectorMetadataIfContainsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpdateConnectorMetadataIfContainsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::update_connector_metadata_if_contains(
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
                        let method = UpdateConnectorMetadataIfContainsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorScopeService/DeleteConnectorIfMetadataContains" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteConnectorIfMetadataContainsSvc<
                        T: ConnectorScopeService,
                    >(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorScopeService,
                    > tonic::server::UnaryService<
                        super::DeleteConnectorIfMetadataContainsRequest,
                    > for DeleteConnectorIfMetadataContainsSvc<T> {
                        type Response = super::DeleteConnectorIfMetadataContainsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::DeleteConnectorIfMetadataContainsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorScopeService>::delete_connector_if_metadata_contains(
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
                        let method = DeleteConnectorIfMetadataContainsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for ConnectorScopeServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.ConnectorScopeService";
    impl<T> tonic::server::NamedService for ConnectorScopeServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod connector_tool_service_client {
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
    pub struct ConnectorToolServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl ConnectorToolServiceClient<tonic::transport::Channel> {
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
    impl<T> ConnectorToolServiceClient<T>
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
        ) -> ConnectorToolServiceClient<InterceptedService<T, F>>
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
            ConnectorToolServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn list_connector_tools(
            &mut self,
            request: impl tonic::IntoRequest<super::ListConnectorToolsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConnectorToolsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/ListConnectorTools",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "ListConnectorTools",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn query_connector_tools(
            &mut self,
            request: impl tonic::IntoRequest<super::QueryConnectorToolsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::QueryConnectorToolsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/QueryConnectorTools",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "QueryConnectorTools",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_connector_tool(
            &mut self,
            request: impl tonic::IntoRequest<super::GetConnectorToolRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorToolResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/GetConnectorTool",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "GetConnectorTool",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn sync_connector_tools(
            &mut self,
            request: impl tonic::IntoRequest<super::SyncConnectorToolsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SyncConnectorToolsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/SyncConnectorTools",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "SyncConnectorTools",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_connector_tools_not_in(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteConnectorToolsNotInRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteConnectorToolsNotInResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/DeleteConnectorToolsNotIn",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "DeleteConnectorToolsNotIn",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_connector_tool_permission(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateConnectorToolPermissionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorToolPermissionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/UpdateConnectorToolPermission",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "UpdateConnectorToolPermission",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn reset_connector_tool_permissions(
            &mut self,
            request: impl tonic::IntoRequest<super::ResetConnectorToolPermissionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResetConnectorToolPermissionsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/ResetConnectorToolPermissions",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "ResetConnectorToolPermissions",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn sync_remote_connector_tools(
            &mut self,
            request: impl tonic::IntoRequest<super::SyncRemoteConnectorToolsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SyncRemoteConnectorToolsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/SyncRemoteConnectorTools",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "SyncRemoteConnectorTools",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn call_connector_tool(
            &mut self,
            request: impl tonic::IntoRequest<super::CallConnectorToolRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CallConnectorToolResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/CallConnectorTool",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "CallConnectorTool",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn start_connector_tool_call(
            &mut self,
            request: impl tonic::IntoRequest<super::StartConnectorToolCallRequest>,
        ) -> std::result::Result<
            tonic::Response<super::StartConnectorToolCallResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/StartConnectorToolCall",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "StartConnectorToolCall",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_connector_tool_call(
            &mut self,
            request: impl tonic::IntoRequest<super::GetConnectorToolCallRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorToolCallResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/GetConnectorToolCall",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "GetConnectorToolCall",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn resolve_connector_tool_call(
            &mut self,
            request: impl tonic::IntoRequest<super::ResolveConnectorToolCallRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveConnectorToolCallResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/ResolveConnectorToolCall",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "ResolveConnectorToolCall",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn cancel_connector_tool_call(
            &mut self,
            request: impl tonic::IntoRequest<super::CancelConnectorToolCallRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CancelConnectorToolCallResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.ConnectorToolService/CancelConnectorToolCall",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.ConnectorToolService",
                        "CancelConnectorToolCall",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod connector_tool_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with ConnectorToolServiceServer.
    #[async_trait]
    pub trait ConnectorToolService: std::marker::Send + std::marker::Sync + 'static {
        async fn list_connector_tools(
            &self,
            request: tonic::Request<super::ListConnectorToolsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListConnectorToolsResponse>,
            tonic::Status,
        >;
        async fn query_connector_tools(
            &self,
            request: tonic::Request<super::QueryConnectorToolsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::QueryConnectorToolsResponse>,
            tonic::Status,
        >;
        async fn get_connector_tool(
            &self,
            request: tonic::Request<super::GetConnectorToolRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorToolResponse>,
            tonic::Status,
        >;
        async fn sync_connector_tools(
            &self,
            request: tonic::Request<super::SyncConnectorToolsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SyncConnectorToolsResponse>,
            tonic::Status,
        >;
        async fn delete_connector_tools_not_in(
            &self,
            request: tonic::Request<super::DeleteConnectorToolsNotInRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteConnectorToolsNotInResponse>,
            tonic::Status,
        >;
        async fn update_connector_tool_permission(
            &self,
            request: tonic::Request<super::UpdateConnectorToolPermissionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateConnectorToolPermissionResponse>,
            tonic::Status,
        >;
        async fn reset_connector_tool_permissions(
            &self,
            request: tonic::Request<super::ResetConnectorToolPermissionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResetConnectorToolPermissionsResponse>,
            tonic::Status,
        >;
        async fn sync_remote_connector_tools(
            &self,
            request: tonic::Request<super::SyncRemoteConnectorToolsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SyncRemoteConnectorToolsResponse>,
            tonic::Status,
        >;
        async fn call_connector_tool(
            &self,
            request: tonic::Request<super::CallConnectorToolRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CallConnectorToolResponse>,
            tonic::Status,
        >;
        async fn start_connector_tool_call(
            &self,
            request: tonic::Request<super::StartConnectorToolCallRequest>,
        ) -> std::result::Result<
            tonic::Response<super::StartConnectorToolCallResponse>,
            tonic::Status,
        >;
        async fn get_connector_tool_call(
            &self,
            request: tonic::Request<super::GetConnectorToolCallRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetConnectorToolCallResponse>,
            tonic::Status,
        >;
        async fn resolve_connector_tool_call(
            &self,
            request: tonic::Request<super::ResolveConnectorToolCallRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ResolveConnectorToolCallResponse>,
            tonic::Status,
        >;
        async fn cancel_connector_tool_call(
            &self,
            request: tonic::Request<super::CancelConnectorToolCallRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CancelConnectorToolCallResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct ConnectorToolServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> ConnectorToolServiceServer<T> {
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
    for ConnectorToolServiceServer<T>
    where
        T: ConnectorToolService,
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
                "/lobehub.v1.integration.ConnectorToolService/ListConnectorTools" => {
                    #[allow(non_camel_case_types)]
                    struct ListConnectorToolsSvc<T: ConnectorToolService>(pub Arc<T>);
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::ListConnectorToolsRequest>
                    for ListConnectorToolsSvc<T> {
                        type Response = super::ListConnectorToolsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListConnectorToolsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::list_connector_tools(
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
                        let method = ListConnectorToolsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/QueryConnectorTools" => {
                    #[allow(non_camel_case_types)]
                    struct QueryConnectorToolsSvc<T: ConnectorToolService>(pub Arc<T>);
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::QueryConnectorToolsRequest>
                    for QueryConnectorToolsSvc<T> {
                        type Response = super::QueryConnectorToolsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::QueryConnectorToolsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::query_connector_tools(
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
                        let method = QueryConnectorToolsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/GetConnectorTool" => {
                    #[allow(non_camel_case_types)]
                    struct GetConnectorToolSvc<T: ConnectorToolService>(pub Arc<T>);
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::GetConnectorToolRequest>
                    for GetConnectorToolSvc<T> {
                        type Response = super::GetConnectorToolResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetConnectorToolRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::get_connector_tool(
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
                        let method = GetConnectorToolSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/SyncConnectorTools" => {
                    #[allow(non_camel_case_types)]
                    struct SyncConnectorToolsSvc<T: ConnectorToolService>(pub Arc<T>);
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::SyncConnectorToolsRequest>
                    for SyncConnectorToolsSvc<T> {
                        type Response = super::SyncConnectorToolsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::SyncConnectorToolsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::sync_connector_tools(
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
                        let method = SyncConnectorToolsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/DeleteConnectorToolsNotIn" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteConnectorToolsNotInSvc<T: ConnectorToolService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<
                        super::DeleteConnectorToolsNotInRequest,
                    > for DeleteConnectorToolsNotInSvc<T> {
                        type Response = super::DeleteConnectorToolsNotInResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::DeleteConnectorToolsNotInRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::delete_connector_tools_not_in(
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
                        let method = DeleteConnectorToolsNotInSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/UpdateConnectorToolPermission" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateConnectorToolPermissionSvc<T: ConnectorToolService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<
                        super::UpdateConnectorToolPermissionRequest,
                    > for UpdateConnectorToolPermissionSvc<T> {
                        type Response = super::UpdateConnectorToolPermissionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpdateConnectorToolPermissionRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::update_connector_tool_permission(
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
                        let method = UpdateConnectorToolPermissionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/ResetConnectorToolPermissions" => {
                    #[allow(non_camel_case_types)]
                    struct ResetConnectorToolPermissionsSvc<T: ConnectorToolService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<
                        super::ResetConnectorToolPermissionsRequest,
                    > for ResetConnectorToolPermissionsSvc<T> {
                        type Response = super::ResetConnectorToolPermissionsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ResetConnectorToolPermissionsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::reset_connector_tool_permissions(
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
                        let method = ResetConnectorToolPermissionsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/SyncRemoteConnectorTools" => {
                    #[allow(non_camel_case_types)]
                    struct SyncRemoteConnectorToolsSvc<T: ConnectorToolService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::SyncRemoteConnectorToolsRequest>
                    for SyncRemoteConnectorToolsSvc<T> {
                        type Response = super::SyncRemoteConnectorToolsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::SyncRemoteConnectorToolsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::sync_remote_connector_tools(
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
                        let method = SyncRemoteConnectorToolsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/CallConnectorTool" => {
                    #[allow(non_camel_case_types)]
                    struct CallConnectorToolSvc<T: ConnectorToolService>(pub Arc<T>);
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::CallConnectorToolRequest>
                    for CallConnectorToolSvc<T> {
                        type Response = super::CallConnectorToolResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CallConnectorToolRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::call_connector_tool(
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
                        let method = CallConnectorToolSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/StartConnectorToolCall" => {
                    #[allow(non_camel_case_types)]
                    struct StartConnectorToolCallSvc<T: ConnectorToolService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::StartConnectorToolCallRequest>
                    for StartConnectorToolCallSvc<T> {
                        type Response = super::StartConnectorToolCallResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::StartConnectorToolCallRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::start_connector_tool_call(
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
                        let method = StartConnectorToolCallSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/GetConnectorToolCall" => {
                    #[allow(non_camel_case_types)]
                    struct GetConnectorToolCallSvc<T: ConnectorToolService>(pub Arc<T>);
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::GetConnectorToolCallRequest>
                    for GetConnectorToolCallSvc<T> {
                        type Response = super::GetConnectorToolCallResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetConnectorToolCallRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::get_connector_tool_call(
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
                        let method = GetConnectorToolCallSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/ResolveConnectorToolCall" => {
                    #[allow(non_camel_case_types)]
                    struct ResolveConnectorToolCallSvc<T: ConnectorToolService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::ResolveConnectorToolCallRequest>
                    for ResolveConnectorToolCallSvc<T> {
                        type Response = super::ResolveConnectorToolCallResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ResolveConnectorToolCallRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::resolve_connector_tool_call(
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
                        let method = ResolveConnectorToolCallSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.ConnectorToolService/CancelConnectorToolCall" => {
                    #[allow(non_camel_case_types)]
                    struct CancelConnectorToolCallSvc<T: ConnectorToolService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: ConnectorToolService,
                    > tonic::server::UnaryService<super::CancelConnectorToolCallRequest>
                    for CancelConnectorToolCallSvc<T> {
                        type Response = super::CancelConnectorToolCallResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::CancelConnectorToolCallRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as ConnectorToolService>::cancel_connector_tool_call(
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
                        let method = CancelConnectorToolCallSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for ConnectorToolServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.ConnectorToolService";
    impl<T> tonic::server::NamedService for ConnectorToolServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod device_service_client {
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
    pub struct DeviceServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl DeviceServiceClient<tonic::transport::Channel> {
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
    impl<T> DeviceServiceClient<T>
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
        ) -> DeviceServiceClient<InterceptedService<T, F>>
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
            DeviceServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn register_device(
            &mut self,
            request: impl tonic::IntoRequest<super::RegisterDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RegisterDeviceResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/RegisterDevice",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "RegisterDevice",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn register_workspace_device(
            &mut self,
            request: impl tonic::IntoRequest<super::RegisterWorkspaceDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RegisterWorkspaceDeviceResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/RegisterWorkspaceDevice",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "RegisterWorkspaceDevice",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_devices(
            &mut self,
            request: impl tonic::IntoRequest<super::ListDevicesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListDevicesResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/ListDevices",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "ListDevices",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_device(
            &mut self,
            request: impl tonic::IntoRequest<super::GetDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetDeviceResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/GetDevice",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new("lobehub.v1.integration.DeviceService", "GetDevice"),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_device(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateDeviceResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/UpdateDevice",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "UpdateDevice",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_device(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteDeviceResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/DeleteDevice",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "DeleteDevice",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn set_workspace_device_visibility(
            &mut self,
            request: impl tonic::IntoRequest<super::SetWorkspaceDeviceVisibilityRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SetWorkspaceDeviceVisibilityResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/SetWorkspaceDeviceVisibility",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "SetWorkspaceDeviceVisibility",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn check_device_exec_access(
            &mut self,
            request: impl tonic::IntoRequest<super::CheckDeviceExecAccessRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CheckDeviceExecAccessResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/CheckDeviceExecAccess",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "CheckDeviceExecAccess",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn grant_device_exec(
            &mut self,
            request: impl tonic::IntoRequest<super::GrantDeviceExecRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GrantDeviceExecResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/GrantDeviceExec",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "GrantDeviceExec",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn revoke_device_exec(
            &mut self,
            request: impl tonic::IntoRequest<super::RevokeDeviceExecRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeDeviceExecResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/RevokeDeviceExec",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "RevokeDeviceExec",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_device_exec_grants(
            &mut self,
            request: impl tonic::IntoRequest<super::ListDeviceExecGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListDeviceExecGrantsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/ListDeviceExecGrants",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "ListDeviceExecGrants",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_managed_device_exec_grants(
            &mut self,
            request: impl tonic::IntoRequest<super::ListManagedDeviceExecGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListManagedDeviceExecGrantsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.DeviceService/ListManagedDeviceExecGrants",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.DeviceService",
                        "ListManagedDeviceExecGrants",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod device_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with DeviceServiceServer.
    #[async_trait]
    pub trait DeviceService: std::marker::Send + std::marker::Sync + 'static {
        async fn register_device(
            &self,
            request: tonic::Request<super::RegisterDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RegisterDeviceResponse>,
            tonic::Status,
        >;
        async fn register_workspace_device(
            &self,
            request: tonic::Request<super::RegisterWorkspaceDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RegisterWorkspaceDeviceResponse>,
            tonic::Status,
        >;
        async fn list_devices(
            &self,
            request: tonic::Request<super::ListDevicesRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListDevicesResponse>,
            tonic::Status,
        >;
        async fn get_device(
            &self,
            request: tonic::Request<super::GetDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetDeviceResponse>,
            tonic::Status,
        >;
        async fn update_device(
            &self,
            request: tonic::Request<super::UpdateDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateDeviceResponse>,
            tonic::Status,
        >;
        async fn delete_device(
            &self,
            request: tonic::Request<super::DeleteDeviceRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteDeviceResponse>,
            tonic::Status,
        >;
        async fn set_workspace_device_visibility(
            &self,
            request: tonic::Request<super::SetWorkspaceDeviceVisibilityRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SetWorkspaceDeviceVisibilityResponse>,
            tonic::Status,
        >;
        async fn check_device_exec_access(
            &self,
            request: tonic::Request<super::CheckDeviceExecAccessRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CheckDeviceExecAccessResponse>,
            tonic::Status,
        >;
        async fn grant_device_exec(
            &self,
            request: tonic::Request<super::GrantDeviceExecRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GrantDeviceExecResponse>,
            tonic::Status,
        >;
        async fn revoke_device_exec(
            &self,
            request: tonic::Request<super::RevokeDeviceExecRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeDeviceExecResponse>,
            tonic::Status,
        >;
        async fn list_device_exec_grants(
            &self,
            request: tonic::Request<super::ListDeviceExecGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListDeviceExecGrantsResponse>,
            tonic::Status,
        >;
        async fn list_managed_device_exec_grants(
            &self,
            request: tonic::Request<super::ListManagedDeviceExecGrantsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListManagedDeviceExecGrantsResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct DeviceServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> DeviceServiceServer<T> {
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
    impl<T, B> tonic::codegen::Service<http::Request<B>> for DeviceServiceServer<T>
    where
        T: DeviceService,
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
                "/lobehub.v1.integration.DeviceService/RegisterDevice" => {
                    #[allow(non_camel_case_types)]
                    struct RegisterDeviceSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::RegisterDeviceRequest>
                    for RegisterDeviceSvc<T> {
                        type Response = super::RegisterDeviceResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RegisterDeviceRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::register_device(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RegisterDeviceSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/RegisterWorkspaceDevice" => {
                    #[allow(non_camel_case_types)]
                    struct RegisterWorkspaceDeviceSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::RegisterWorkspaceDeviceRequest>
                    for RegisterWorkspaceDeviceSvc<T> {
                        type Response = super::RegisterWorkspaceDeviceResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RegisterWorkspaceDeviceRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::register_workspace_device(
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
                        let method = RegisterWorkspaceDeviceSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/ListDevices" => {
                    #[allow(non_camel_case_types)]
                    struct ListDevicesSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::ListDevicesRequest>
                    for ListDevicesSvc<T> {
                        type Response = super::ListDevicesResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListDevicesRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::list_devices(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListDevicesSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/GetDevice" => {
                    #[allow(non_camel_case_types)]
                    struct GetDeviceSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::GetDeviceRequest>
                    for GetDeviceSvc<T> {
                        type Response = super::GetDeviceResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetDeviceRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::get_device(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetDeviceSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/UpdateDevice" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateDeviceSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::UpdateDeviceRequest>
                    for UpdateDeviceSvc<T> {
                        type Response = super::UpdateDeviceResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateDeviceRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::update_device(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateDeviceSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/DeleteDevice" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteDeviceSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::DeleteDeviceRequest>
                    for DeleteDeviceSvc<T> {
                        type Response = super::DeleteDeviceResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteDeviceRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::delete_device(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteDeviceSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/SetWorkspaceDeviceVisibility" => {
                    #[allow(non_camel_case_types)]
                    struct SetWorkspaceDeviceVisibilitySvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<
                        super::SetWorkspaceDeviceVisibilityRequest,
                    > for SetWorkspaceDeviceVisibilitySvc<T> {
                        type Response = super::SetWorkspaceDeviceVisibilityResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::SetWorkspaceDeviceVisibilityRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::set_workspace_device_visibility(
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
                        let method = SetWorkspaceDeviceVisibilitySvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/CheckDeviceExecAccess" => {
                    #[allow(non_camel_case_types)]
                    struct CheckDeviceExecAccessSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::CheckDeviceExecAccessRequest>
                    for CheckDeviceExecAccessSvc<T> {
                        type Response = super::CheckDeviceExecAccessResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CheckDeviceExecAccessRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::check_device_exec_access(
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
                        let method = CheckDeviceExecAccessSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/GrantDeviceExec" => {
                    #[allow(non_camel_case_types)]
                    struct GrantDeviceExecSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::GrantDeviceExecRequest>
                    for GrantDeviceExecSvc<T> {
                        type Response = super::GrantDeviceExecResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GrantDeviceExecRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::grant_device_exec(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GrantDeviceExecSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/RevokeDeviceExec" => {
                    #[allow(non_camel_case_types)]
                    struct RevokeDeviceExecSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::RevokeDeviceExecRequest>
                    for RevokeDeviceExecSvc<T> {
                        type Response = super::RevokeDeviceExecResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RevokeDeviceExecRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::revoke_device_exec(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = RevokeDeviceExecSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/ListDeviceExecGrants" => {
                    #[allow(non_camel_case_types)]
                    struct ListDeviceExecGrantsSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<super::ListDeviceExecGrantsRequest>
                    for ListDeviceExecGrantsSvc<T> {
                        type Response = super::ListDeviceExecGrantsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListDeviceExecGrantsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::list_device_exec_grants(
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
                        let method = ListDeviceExecGrantsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.DeviceService/ListManagedDeviceExecGrants" => {
                    #[allow(non_camel_case_types)]
                    struct ListManagedDeviceExecGrantsSvc<T: DeviceService>(pub Arc<T>);
                    impl<
                        T: DeviceService,
                    > tonic::server::UnaryService<
                        super::ListManagedDeviceExecGrantsRequest,
                    > for ListManagedDeviceExecGrantsSvc<T> {
                        type Response = super::ListManagedDeviceExecGrantsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListManagedDeviceExecGrantsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as DeviceService>::list_managed_device_exec_grants(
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
                        let method = ListManagedDeviceExecGrantsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for DeviceServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.DeviceService";
    impl<T> tonic::server::NamedService for DeviceServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod inbound_webhook_service_client {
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
    pub struct InboundWebhookServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl InboundWebhookServiceClient<tonic::transport::Channel> {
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
    impl<T> InboundWebhookServiceClient<T>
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
        ) -> InboundWebhookServiceClient<InterceptedService<T, F>>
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
            InboundWebhookServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn create_inbound_webhook(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateInboundWebhookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateInboundWebhookResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/CreateInboundWebhook",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "CreateInboundWebhook",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_inbound_webhook(
            &mut self,
            request: impl tonic::IntoRequest<super::GetInboundWebhookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInboundWebhookResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/GetInboundWebhook",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "GetInboundWebhook",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_inbound_webhooks(
            &mut self,
            request: impl tonic::IntoRequest<super::ListInboundWebhooksRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInboundWebhooksResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/ListInboundWebhooks",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "ListInboundWebhooks",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_inbound_webhook(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateInboundWebhookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateInboundWebhookResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/UpdateInboundWebhook",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "UpdateInboundWebhook",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_inbound_webhook(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteInboundWebhookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteInboundWebhookResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/DeleteInboundWebhook",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "DeleteInboundWebhook",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn rotate_inbound_webhook_secret(
            &mut self,
            request: impl tonic::IntoRequest<super::RotateInboundWebhookSecretRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RotateInboundWebhookSecretResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/RotateInboundWebhookSecret",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "RotateInboundWebhookSecret",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn merge_inbound_webhook_state(
            &mut self,
            request: impl tonic::IntoRequest<super::MergeInboundWebhookStateRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MergeInboundWebhookStateResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/MergeInboundWebhookState",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "MergeInboundWebhookState",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn reserve_inbound_webhook_wake(
            &mut self,
            request: impl tonic::IntoRequest<super::ReserveInboundWebhookWakeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReserveInboundWebhookWakeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/ReserveInboundWebhookWake",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "ReserveInboundWebhookWake",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn release_inbound_webhook_wake(
            &mut self,
            request: impl tonic::IntoRequest<super::ReleaseInboundWebhookWakeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReleaseInboundWebhookWakeResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/ReleaseInboundWebhookWake",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "ReleaseInboundWebhookWake",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_inbound_webhook_delivery_targets(
            &mut self,
            request: impl tonic::IntoRequest<
                super::ListInboundWebhookDeliveryTargetsRequest,
            >,
        ) -> std::result::Result<
            tonic::Response<super::ListInboundWebhookDeliveryTargetsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/ListInboundWebhookDeliveryTargets",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "ListInboundWebhookDeliveryTargets",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn upsert_inbound_webhook_route(
            &mut self,
            request: impl tonic::IntoRequest<super::UpsertInboundWebhookRouteRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpsertInboundWebhookRouteResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/UpsertInboundWebhookRoute",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "UpsertInboundWebhookRoute",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn remove_inbound_webhook_route(
            &mut self,
            request: impl tonic::IntoRequest<super::RemoveInboundWebhookRouteRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveInboundWebhookRouteResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/RemoveInboundWebhookRoute",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "RemoveInboundWebhookRoute",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn record_inbound_webhook_delivery(
            &mut self,
            request: impl tonic::IntoRequest<super::RecordInboundWebhookDeliveryRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecordInboundWebhookDeliveryResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/RecordInboundWebhookDelivery",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "RecordInboundWebhookDelivery",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn record_inbound_webhook_run_started(
            &mut self,
            request: impl tonic::IntoRequest<
                super::RecordInboundWebhookRunStartedRequest,
            >,
        ) -> std::result::Result<
            tonic::Response<super::RecordInboundWebhookRunStartedResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/RecordInboundWebhookRunStarted",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "RecordInboundWebhookRunStarted",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_inbound_webhook_if_status(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateInboundWebhookIfStatusRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateInboundWebhookIfStatusResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.InboundWebhookService/UpdateInboundWebhookIfStatus",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.InboundWebhookService",
                        "UpdateInboundWebhookIfStatus",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod inbound_webhook_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with InboundWebhookServiceServer.
    #[async_trait]
    pub trait InboundWebhookService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_inbound_webhook(
            &self,
            request: tonic::Request<super::CreateInboundWebhookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateInboundWebhookResponse>,
            tonic::Status,
        >;
        async fn get_inbound_webhook(
            &self,
            request: tonic::Request<super::GetInboundWebhookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInboundWebhookResponse>,
            tonic::Status,
        >;
        async fn list_inbound_webhooks(
            &self,
            request: tonic::Request<super::ListInboundWebhooksRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInboundWebhooksResponse>,
            tonic::Status,
        >;
        async fn update_inbound_webhook(
            &self,
            request: tonic::Request<super::UpdateInboundWebhookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateInboundWebhookResponse>,
            tonic::Status,
        >;
        async fn delete_inbound_webhook(
            &self,
            request: tonic::Request<super::DeleteInboundWebhookRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteInboundWebhookResponse>,
            tonic::Status,
        >;
        async fn rotate_inbound_webhook_secret(
            &self,
            request: tonic::Request<super::RotateInboundWebhookSecretRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RotateInboundWebhookSecretResponse>,
            tonic::Status,
        >;
        async fn merge_inbound_webhook_state(
            &self,
            request: tonic::Request<super::MergeInboundWebhookStateRequest>,
        ) -> std::result::Result<
            tonic::Response<super::MergeInboundWebhookStateResponse>,
            tonic::Status,
        >;
        async fn reserve_inbound_webhook_wake(
            &self,
            request: tonic::Request<super::ReserveInboundWebhookWakeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReserveInboundWebhookWakeResponse>,
            tonic::Status,
        >;
        async fn release_inbound_webhook_wake(
            &self,
            request: tonic::Request<super::ReleaseInboundWebhookWakeRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ReleaseInboundWebhookWakeResponse>,
            tonic::Status,
        >;
        async fn list_inbound_webhook_delivery_targets(
            &self,
            request: tonic::Request<super::ListInboundWebhookDeliveryTargetsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInboundWebhookDeliveryTargetsResponse>,
            tonic::Status,
        >;
        async fn upsert_inbound_webhook_route(
            &self,
            request: tonic::Request<super::UpsertInboundWebhookRouteRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpsertInboundWebhookRouteResponse>,
            tonic::Status,
        >;
        async fn remove_inbound_webhook_route(
            &self,
            request: tonic::Request<super::RemoveInboundWebhookRouteRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RemoveInboundWebhookRouteResponse>,
            tonic::Status,
        >;
        async fn record_inbound_webhook_delivery(
            &self,
            request: tonic::Request<super::RecordInboundWebhookDeliveryRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecordInboundWebhookDeliveryResponse>,
            tonic::Status,
        >;
        async fn record_inbound_webhook_run_started(
            &self,
            request: tonic::Request<super::RecordInboundWebhookRunStartedRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RecordInboundWebhookRunStartedResponse>,
            tonic::Status,
        >;
        async fn update_inbound_webhook_if_status(
            &self,
            request: tonic::Request<super::UpdateInboundWebhookIfStatusRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateInboundWebhookIfStatusResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct InboundWebhookServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> InboundWebhookServiceServer<T> {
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
    for InboundWebhookServiceServer<T>
    where
        T: InboundWebhookService,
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
                "/lobehub.v1.integration.InboundWebhookService/CreateInboundWebhook" => {
                    #[allow(non_camel_case_types)]
                    struct CreateInboundWebhookSvc<T: InboundWebhookService>(pub Arc<T>);
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<super::CreateInboundWebhookRequest>
                    for CreateInboundWebhookSvc<T> {
                        type Response = super::CreateInboundWebhookResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateInboundWebhookRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::create_inbound_webhook(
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
                        let method = CreateInboundWebhookSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/GetInboundWebhook" => {
                    #[allow(non_camel_case_types)]
                    struct GetInboundWebhookSvc<T: InboundWebhookService>(pub Arc<T>);
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<super::GetInboundWebhookRequest>
                    for GetInboundWebhookSvc<T> {
                        type Response = super::GetInboundWebhookResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetInboundWebhookRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::get_inbound_webhook(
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
                        let method = GetInboundWebhookSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/ListInboundWebhooks" => {
                    #[allow(non_camel_case_types)]
                    struct ListInboundWebhooksSvc<T: InboundWebhookService>(pub Arc<T>);
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<super::ListInboundWebhooksRequest>
                    for ListInboundWebhooksSvc<T> {
                        type Response = super::ListInboundWebhooksResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListInboundWebhooksRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::list_inbound_webhooks(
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
                        let method = ListInboundWebhooksSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/UpdateInboundWebhook" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateInboundWebhookSvc<T: InboundWebhookService>(pub Arc<T>);
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<super::UpdateInboundWebhookRequest>
                    for UpdateInboundWebhookSvc<T> {
                        type Response = super::UpdateInboundWebhookResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateInboundWebhookRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::update_inbound_webhook(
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
                        let method = UpdateInboundWebhookSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/DeleteInboundWebhook" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteInboundWebhookSvc<T: InboundWebhookService>(pub Arc<T>);
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<super::DeleteInboundWebhookRequest>
                    for DeleteInboundWebhookSvc<T> {
                        type Response = super::DeleteInboundWebhookResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteInboundWebhookRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::delete_inbound_webhook(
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
                        let method = DeleteInboundWebhookSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/RotateInboundWebhookSecret" => {
                    #[allow(non_camel_case_types)]
                    struct RotateInboundWebhookSecretSvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::RotateInboundWebhookSecretRequest,
                    > for RotateInboundWebhookSecretSvc<T> {
                        type Response = super::RotateInboundWebhookSecretResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RotateInboundWebhookSecretRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::rotate_inbound_webhook_secret(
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
                        let method = RotateInboundWebhookSecretSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/MergeInboundWebhookState" => {
                    #[allow(non_camel_case_types)]
                    struct MergeInboundWebhookStateSvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<super::MergeInboundWebhookStateRequest>
                    for MergeInboundWebhookStateSvc<T> {
                        type Response = super::MergeInboundWebhookStateResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::MergeInboundWebhookStateRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::merge_inbound_webhook_state(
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
                        let method = MergeInboundWebhookStateSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/ReserveInboundWebhookWake" => {
                    #[allow(non_camel_case_types)]
                    struct ReserveInboundWebhookWakeSvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::ReserveInboundWebhookWakeRequest,
                    > for ReserveInboundWebhookWakeSvc<T> {
                        type Response = super::ReserveInboundWebhookWakeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ReserveInboundWebhookWakeRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::reserve_inbound_webhook_wake(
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
                        let method = ReserveInboundWebhookWakeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/ReleaseInboundWebhookWake" => {
                    #[allow(non_camel_case_types)]
                    struct ReleaseInboundWebhookWakeSvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::ReleaseInboundWebhookWakeRequest,
                    > for ReleaseInboundWebhookWakeSvc<T> {
                        type Response = super::ReleaseInboundWebhookWakeResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ReleaseInboundWebhookWakeRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::release_inbound_webhook_wake(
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
                        let method = ReleaseInboundWebhookWakeSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/ListInboundWebhookDeliveryTargets" => {
                    #[allow(non_camel_case_types)]
                    struct ListInboundWebhookDeliveryTargetsSvc<
                        T: InboundWebhookService,
                    >(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::ListInboundWebhookDeliveryTargetsRequest,
                    > for ListInboundWebhookDeliveryTargetsSvc<T> {
                        type Response = super::ListInboundWebhookDeliveryTargetsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ListInboundWebhookDeliveryTargetsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::list_inbound_webhook_delivery_targets(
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
                        let method = ListInboundWebhookDeliveryTargetsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/UpsertInboundWebhookRoute" => {
                    #[allow(non_camel_case_types)]
                    struct UpsertInboundWebhookRouteSvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::UpsertInboundWebhookRouteRequest,
                    > for UpsertInboundWebhookRouteSvc<T> {
                        type Response = super::UpsertInboundWebhookRouteResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpsertInboundWebhookRouteRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::upsert_inbound_webhook_route(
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
                        let method = UpsertInboundWebhookRouteSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/RemoveInboundWebhookRoute" => {
                    #[allow(non_camel_case_types)]
                    struct RemoveInboundWebhookRouteSvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::RemoveInboundWebhookRouteRequest,
                    > for RemoveInboundWebhookRouteSvc<T> {
                        type Response = super::RemoveInboundWebhookRouteResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RemoveInboundWebhookRouteRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::remove_inbound_webhook_route(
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
                        let method = RemoveInboundWebhookRouteSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/RecordInboundWebhookDelivery" => {
                    #[allow(non_camel_case_types)]
                    struct RecordInboundWebhookDeliverySvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::RecordInboundWebhookDeliveryRequest,
                    > for RecordInboundWebhookDeliverySvc<T> {
                        type Response = super::RecordInboundWebhookDeliveryResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RecordInboundWebhookDeliveryRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::record_inbound_webhook_delivery(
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
                        let method = RecordInboundWebhookDeliverySvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/RecordInboundWebhookRunStarted" => {
                    #[allow(non_camel_case_types)]
                    struct RecordInboundWebhookRunStartedSvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::RecordInboundWebhookRunStartedRequest,
                    > for RecordInboundWebhookRunStartedSvc<T> {
                        type Response = super::RecordInboundWebhookRunStartedResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RecordInboundWebhookRunStartedRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::record_inbound_webhook_run_started(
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
                        let method = RecordInboundWebhookRunStartedSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.InboundWebhookService/UpdateInboundWebhookIfStatus" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateInboundWebhookIfStatusSvc<T: InboundWebhookService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: InboundWebhookService,
                    > tonic::server::UnaryService<
                        super::UpdateInboundWebhookIfStatusRequest,
                    > for UpdateInboundWebhookIfStatusSvc<T> {
                        type Response = super::UpdateInboundWebhookIfStatusResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::UpdateInboundWebhookIfStatusRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as InboundWebhookService>::update_inbound_webhook_if_status(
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
                        let method = UpdateInboundWebhookIfStatusSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for InboundWebhookServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.InboundWebhookService";
    impl<T> tonic::server::NamedService for InboundWebhookServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod messenger_installation_service_client {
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
    pub struct MessengerInstallationServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl MessengerInstallationServiceClient<tonic::transport::Channel> {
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
    impl<T> MessengerInstallationServiceClient<T>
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
        ) -> MessengerInstallationServiceClient<InterceptedService<T, F>>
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
            MessengerInstallationServiceClient::new(
                InterceptedService::new(inner, interceptor),
            )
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
        pub async fn upsert_installation(
            &mut self,
            request: impl tonic::IntoRequest<super::UpsertInstallationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpsertInstallationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerInstallationService/UpsertInstallation",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerInstallationService",
                        "UpsertInstallation",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_installation(
            &mut self,
            request: impl tonic::IntoRequest<super::GetInstallationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInstallationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerInstallationService/GetInstallation",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerInstallationService",
                        "GetInstallation",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_installations(
            &mut self,
            request: impl tonic::IntoRequest<super::ListInstallationsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInstallationsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerInstallationService/ListInstallations",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerInstallationService",
                        "ListInstallations",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn revoke_installation(
            &mut self,
            request: impl tonic::IntoRequest<super::RevokeInstallationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeInstallationResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerInstallationService/RevokeInstallation",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerInstallationService",
                        "RevokeInstallation",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn rotate_installation_credentials(
            &mut self,
            request: impl tonic::IntoRequest<super::RotateInstallationCredentialsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RotateInstallationCredentialsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerInstallationService/RotateInstallationCredentials",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerInstallationService",
                        "RotateInstallationCredentials",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod messenger_installation_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with MessengerInstallationServiceServer.
    #[async_trait]
    pub trait MessengerInstallationService: std::marker::Send + std::marker::Sync + 'static {
        async fn upsert_installation(
            &self,
            request: tonic::Request<super::UpsertInstallationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpsertInstallationResponse>,
            tonic::Status,
        >;
        async fn get_installation(
            &self,
            request: tonic::Request<super::GetInstallationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInstallationResponse>,
            tonic::Status,
        >;
        async fn list_installations(
            &self,
            request: tonic::Request<super::ListInstallationsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInstallationsResponse>,
            tonic::Status,
        >;
        async fn revoke_installation(
            &self,
            request: tonic::Request<super::RevokeInstallationRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RevokeInstallationResponse>,
            tonic::Status,
        >;
        async fn rotate_installation_credentials(
            &self,
            request: tonic::Request<super::RotateInstallationCredentialsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::RotateInstallationCredentialsResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct MessengerInstallationServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> MessengerInstallationServiceServer<T> {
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
    for MessengerInstallationServiceServer<T>
    where
        T: MessengerInstallationService,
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
                "/lobehub.v1.integration.MessengerInstallationService/UpsertInstallation" => {
                    #[allow(non_camel_case_types)]
                    struct UpsertInstallationSvc<T: MessengerInstallationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerInstallationService,
                    > tonic::server::UnaryService<super::UpsertInstallationRequest>
                    for UpsertInstallationSvc<T> {
                        type Response = super::UpsertInstallationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpsertInstallationRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerInstallationService>::upsert_installation(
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
                        let method = UpsertInstallationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerInstallationService/GetInstallation" => {
                    #[allow(non_camel_case_types)]
                    struct GetInstallationSvc<T: MessengerInstallationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerInstallationService,
                    > tonic::server::UnaryService<super::GetInstallationRequest>
                    for GetInstallationSvc<T> {
                        type Response = super::GetInstallationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetInstallationRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerInstallationService>::get_installation(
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
                        let method = GetInstallationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerInstallationService/ListInstallations" => {
                    #[allow(non_camel_case_types)]
                    struct ListInstallationsSvc<T: MessengerInstallationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerInstallationService,
                    > tonic::server::UnaryService<super::ListInstallationsRequest>
                    for ListInstallationsSvc<T> {
                        type Response = super::ListInstallationsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListInstallationsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerInstallationService>::list_installations(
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
                        let method = ListInstallationsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerInstallationService/RevokeInstallation" => {
                    #[allow(non_camel_case_types)]
                    struct RevokeInstallationSvc<T: MessengerInstallationService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerInstallationService,
                    > tonic::server::UnaryService<super::RevokeInstallationRequest>
                    for RevokeInstallationSvc<T> {
                        type Response = super::RevokeInstallationResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::RevokeInstallationRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerInstallationService>::revoke_installation(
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
                        let method = RevokeInstallationSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerInstallationService/RotateInstallationCredentials" => {
                    #[allow(non_camel_case_types)]
                    struct RotateInstallationCredentialsSvc<
                        T: MessengerInstallationService,
                    >(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerInstallationService,
                    > tonic::server::UnaryService<
                        super::RotateInstallationCredentialsRequest,
                    > for RotateInstallationCredentialsSvc<T> {
                        type Response = super::RotateInstallationCredentialsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::RotateInstallationCredentialsRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerInstallationService>::rotate_installation_credentials(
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
                        let method = RotateInstallationCredentialsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for MessengerInstallationServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.MessengerInstallationService";
    impl<T> tonic::server::NamedService for MessengerInstallationServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod messenger_account_link_service_client {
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
    pub struct MessengerAccountLinkServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl MessengerAccountLinkServiceClient<tonic::transport::Channel> {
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
    impl<T> MessengerAccountLinkServiceClient<T>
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
        ) -> MessengerAccountLinkServiceClient<InterceptedService<T, F>>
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
            MessengerAccountLinkServiceClient::new(
                InterceptedService::new(inner, interceptor),
            )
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
        pub async fn upsert_messenger_link(
            &mut self,
            request: impl tonic::IntoRequest<super::UpsertMessengerLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpsertMessengerLinkResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/UpsertMessengerLink",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "UpsertMessengerLink",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_messenger_link(
            &mut self,
            request: impl tonic::IntoRequest<super::GetMessengerLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessengerLinkResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/GetMessengerLink",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "GetMessengerLink",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_messenger_links(
            &mut self,
            request: impl tonic::IntoRequest<super::ListMessengerLinksRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMessengerLinksResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/ListMessengerLinks",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "ListMessengerLinks",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn set_messenger_link_active_agent(
            &mut self,
            request: impl tonic::IntoRequest<super::SetMessengerLinkActiveAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SetMessengerLinkActiveAgentResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/SetMessengerLinkActiveAgent",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "SetMessengerLinkActiveAgent",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn unlink_messenger(
            &mut self,
            request: impl tonic::IntoRequest<super::UnlinkMessengerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnlinkMessengerResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/UnlinkMessenger",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "UnlinkMessenger",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn issue_messenger_link_token(
            &mut self,
            request: impl tonic::IntoRequest<super::IssueMessengerLinkTokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::IssueMessengerLinkTokenResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/IssueMessengerLinkToken",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "IssueMessengerLinkToken",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn peek_messenger_link_token(
            &mut self,
            request: impl tonic::IntoRequest<super::PeekMessengerLinkTokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PeekMessengerLinkTokenResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/PeekMessengerLinkToken",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "PeekMessengerLinkToken",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn consume_messenger_link_token(
            &mut self,
            request: impl tonic::IntoRequest<super::ConsumeMessengerLinkTokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ConsumeMessengerLinkTokenResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/ConsumeMessengerLinkToken",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "ConsumeMessengerLinkToken",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn peek_consumed_messenger_link_token(
            &mut self,
            request: impl tonic::IntoRequest<
                super::PeekConsumedMessengerLinkTokenRequest,
            >,
        ) -> std::result::Result<
            tonic::Response<super::PeekConsumedMessengerLinkTokenResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.MessengerAccountLinkService/PeekConsumedMessengerLinkToken",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.MessengerAccountLinkService",
                        "PeekConsumedMessengerLinkToken",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod messenger_account_link_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with MessengerAccountLinkServiceServer.
    #[async_trait]
    pub trait MessengerAccountLinkService: std::marker::Send + std::marker::Sync + 'static {
        async fn upsert_messenger_link(
            &self,
            request: tonic::Request<super::UpsertMessengerLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpsertMessengerLinkResponse>,
            tonic::Status,
        >;
        async fn get_messenger_link(
            &self,
            request: tonic::Request<super::GetMessengerLinkRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetMessengerLinkResponse>,
            tonic::Status,
        >;
        async fn list_messenger_links(
            &self,
            request: tonic::Request<super::ListMessengerLinksRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListMessengerLinksResponse>,
            tonic::Status,
        >;
        async fn set_messenger_link_active_agent(
            &self,
            request: tonic::Request<super::SetMessengerLinkActiveAgentRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SetMessengerLinkActiveAgentResponse>,
            tonic::Status,
        >;
        async fn unlink_messenger(
            &self,
            request: tonic::Request<super::UnlinkMessengerRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnlinkMessengerResponse>,
            tonic::Status,
        >;
        async fn issue_messenger_link_token(
            &self,
            request: tonic::Request<super::IssueMessengerLinkTokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::IssueMessengerLinkTokenResponse>,
            tonic::Status,
        >;
        async fn peek_messenger_link_token(
            &self,
            request: tonic::Request<super::PeekMessengerLinkTokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PeekMessengerLinkTokenResponse>,
            tonic::Status,
        >;
        async fn consume_messenger_link_token(
            &self,
            request: tonic::Request<super::ConsumeMessengerLinkTokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ConsumeMessengerLinkTokenResponse>,
            tonic::Status,
        >;
        async fn peek_consumed_messenger_link_token(
            &self,
            request: tonic::Request<super::PeekConsumedMessengerLinkTokenRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PeekConsumedMessengerLinkTokenResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct MessengerAccountLinkServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> MessengerAccountLinkServiceServer<T> {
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
    for MessengerAccountLinkServiceServer<T>
    where
        T: MessengerAccountLinkService,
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
                "/lobehub.v1.integration.MessengerAccountLinkService/UpsertMessengerLink" => {
                    #[allow(non_camel_case_types)]
                    struct UpsertMessengerLinkSvc<T: MessengerAccountLinkService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<super::UpsertMessengerLinkRequest>
                    for UpsertMessengerLinkSvc<T> {
                        type Response = super::UpsertMessengerLinkResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpsertMessengerLinkRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::upsert_messenger_link(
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
                        let method = UpsertMessengerLinkSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerAccountLinkService/GetMessengerLink" => {
                    #[allow(non_camel_case_types)]
                    struct GetMessengerLinkSvc<T: MessengerAccountLinkService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<super::GetMessengerLinkRequest>
                    for GetMessengerLinkSvc<T> {
                        type Response = super::GetMessengerLinkResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetMessengerLinkRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::get_messenger_link(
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
                        let method = GetMessengerLinkSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerAccountLinkService/ListMessengerLinks" => {
                    #[allow(non_camel_case_types)]
                    struct ListMessengerLinksSvc<T: MessengerAccountLinkService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<super::ListMessengerLinksRequest>
                    for ListMessengerLinksSvc<T> {
                        type Response = super::ListMessengerLinksResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListMessengerLinksRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::list_messenger_links(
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
                        let method = ListMessengerLinksSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerAccountLinkService/SetMessengerLinkActiveAgent" => {
                    #[allow(non_camel_case_types)]
                    struct SetMessengerLinkActiveAgentSvc<
                        T: MessengerAccountLinkService,
                    >(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<
                        super::SetMessengerLinkActiveAgentRequest,
                    > for SetMessengerLinkActiveAgentSvc<T> {
                        type Response = super::SetMessengerLinkActiveAgentResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::SetMessengerLinkActiveAgentRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::set_messenger_link_active_agent(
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
                        let method = SetMessengerLinkActiveAgentSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerAccountLinkService/UnlinkMessenger" => {
                    #[allow(non_camel_case_types)]
                    struct UnlinkMessengerSvc<T: MessengerAccountLinkService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<super::UnlinkMessengerRequest>
                    for UnlinkMessengerSvc<T> {
                        type Response = super::UnlinkMessengerResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UnlinkMessengerRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::unlink_messenger(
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
                        let method = UnlinkMessengerSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerAccountLinkService/IssueMessengerLinkToken" => {
                    #[allow(non_camel_case_types)]
                    struct IssueMessengerLinkTokenSvc<T: MessengerAccountLinkService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<super::IssueMessengerLinkTokenRequest>
                    for IssueMessengerLinkTokenSvc<T> {
                        type Response = super::IssueMessengerLinkTokenResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::IssueMessengerLinkTokenRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::issue_messenger_link_token(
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
                        let method = IssueMessengerLinkTokenSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerAccountLinkService/PeekMessengerLinkToken" => {
                    #[allow(non_camel_case_types)]
                    struct PeekMessengerLinkTokenSvc<T: MessengerAccountLinkService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<super::PeekMessengerLinkTokenRequest>
                    for PeekMessengerLinkTokenSvc<T> {
                        type Response = super::PeekMessengerLinkTokenResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::PeekMessengerLinkTokenRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::peek_messenger_link_token(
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
                        let method = PeekMessengerLinkTokenSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerAccountLinkService/ConsumeMessengerLinkToken" => {
                    #[allow(non_camel_case_types)]
                    struct ConsumeMessengerLinkTokenSvc<T: MessengerAccountLinkService>(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<
                        super::ConsumeMessengerLinkTokenRequest,
                    > for ConsumeMessengerLinkTokenSvc<T> {
                        type Response = super::ConsumeMessengerLinkTokenResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::ConsumeMessengerLinkTokenRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::consume_messenger_link_token(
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
                        let method = ConsumeMessengerLinkTokenSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.MessengerAccountLinkService/PeekConsumedMessengerLinkToken" => {
                    #[allow(non_camel_case_types)]
                    struct PeekConsumedMessengerLinkTokenSvc<
                        T: MessengerAccountLinkService,
                    >(
                        pub Arc<T>,
                    );
                    impl<
                        T: MessengerAccountLinkService,
                    > tonic::server::UnaryService<
                        super::PeekConsumedMessengerLinkTokenRequest,
                    > for PeekConsumedMessengerLinkTokenSvc<T> {
                        type Response = super::PeekConsumedMessengerLinkTokenResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::PeekConsumedMessengerLinkTokenRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as MessengerAccountLinkService>::peek_consumed_messenger_link_token(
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
                        let method = PeekConsumedMessengerLinkTokenSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for MessengerAccountLinkServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.MessengerAccountLinkService";
    impl<T> tonic::server::NamedService for MessengerAccountLinkServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod plugin_service_client {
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
    pub struct PluginServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl PluginServiceClient<tonic::transport::Channel> {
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
    impl<T> PluginServiceClient<T>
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
        ) -> PluginServiceClient<InterceptedService<T, F>>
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
            PluginServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn list_installed_plugins(
            &mut self,
            request: impl tonic::IntoRequest<super::ListInstalledPluginsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInstalledPluginsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.PluginService/ListInstalledPlugins",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.PluginService",
                        "ListInstalledPlugins",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_installed_plugin(
            &mut self,
            request: impl tonic::IntoRequest<super::GetInstalledPluginRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInstalledPluginResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.PluginService/GetInstalledPlugin",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.PluginService",
                        "GetInstalledPlugin",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn install_plugin(
            &mut self,
            request: impl tonic::IntoRequest<super::InstallPluginRequest>,
        ) -> std::result::Result<
            tonic::Response<super::InstallPluginResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.PluginService/InstallPlugin",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.PluginService",
                        "InstallPlugin",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_installed_plugin(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateInstalledPluginRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateInstalledPluginResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.PluginService/UpdateInstalledPlugin",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.PluginService",
                        "UpdateInstalledPlugin",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn set_installed_plugin_enabled(
            &mut self,
            request: impl tonic::IntoRequest<super::SetInstalledPluginEnabledRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SetInstalledPluginEnabledResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.PluginService/SetInstalledPluginEnabled",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.PluginService",
                        "SetInstalledPluginEnabled",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn uninstall_plugin(
            &mut self,
            request: impl tonic::IntoRequest<super::UninstallPluginRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UninstallPluginResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.PluginService/UninstallPlugin",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.PluginService",
                        "UninstallPlugin",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod plugin_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with PluginServiceServer.
    #[async_trait]
    pub trait PluginService: std::marker::Send + std::marker::Sync + 'static {
        async fn list_installed_plugins(
            &self,
            request: tonic::Request<super::ListInstalledPluginsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListInstalledPluginsResponse>,
            tonic::Status,
        >;
        async fn get_installed_plugin(
            &self,
            request: tonic::Request<super::GetInstalledPluginRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetInstalledPluginResponse>,
            tonic::Status,
        >;
        async fn install_plugin(
            &self,
            request: tonic::Request<super::InstallPluginRequest>,
        ) -> std::result::Result<
            tonic::Response<super::InstallPluginResponse>,
            tonic::Status,
        >;
        async fn update_installed_plugin(
            &self,
            request: tonic::Request<super::UpdateInstalledPluginRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateInstalledPluginResponse>,
            tonic::Status,
        >;
        async fn set_installed_plugin_enabled(
            &self,
            request: tonic::Request<super::SetInstalledPluginEnabledRequest>,
        ) -> std::result::Result<
            tonic::Response<super::SetInstalledPluginEnabledResponse>,
            tonic::Status,
        >;
        async fn uninstall_plugin(
            &self,
            request: tonic::Request<super::UninstallPluginRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UninstallPluginResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct PluginServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> PluginServiceServer<T> {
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
    impl<T, B> tonic::codegen::Service<http::Request<B>> for PluginServiceServer<T>
    where
        T: PluginService,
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
                "/lobehub.v1.integration.PluginService/ListInstalledPlugins" => {
                    #[allow(non_camel_case_types)]
                    struct ListInstalledPluginsSvc<T: PluginService>(pub Arc<T>);
                    impl<
                        T: PluginService,
                    > tonic::server::UnaryService<super::ListInstalledPluginsRequest>
                    for ListInstalledPluginsSvc<T> {
                        type Response = super::ListInstalledPluginsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListInstalledPluginsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as PluginService>::list_installed_plugins(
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
                        let method = ListInstalledPluginsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.PluginService/GetInstalledPlugin" => {
                    #[allow(non_camel_case_types)]
                    struct GetInstalledPluginSvc<T: PluginService>(pub Arc<T>);
                    impl<
                        T: PluginService,
                    > tonic::server::UnaryService<super::GetInstalledPluginRequest>
                    for GetInstalledPluginSvc<T> {
                        type Response = super::GetInstalledPluginResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetInstalledPluginRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as PluginService>::get_installed_plugin(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetInstalledPluginSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.PluginService/InstallPlugin" => {
                    #[allow(non_camel_case_types)]
                    struct InstallPluginSvc<T: PluginService>(pub Arc<T>);
                    impl<
                        T: PluginService,
                    > tonic::server::UnaryService<super::InstallPluginRequest>
                    for InstallPluginSvc<T> {
                        type Response = super::InstallPluginResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::InstallPluginRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as PluginService>::install_plugin(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = InstallPluginSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.PluginService/UpdateInstalledPlugin" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateInstalledPluginSvc<T: PluginService>(pub Arc<T>);
                    impl<
                        T: PluginService,
                    > tonic::server::UnaryService<super::UpdateInstalledPluginRequest>
                    for UpdateInstalledPluginSvc<T> {
                        type Response = super::UpdateInstalledPluginResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateInstalledPluginRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as PluginService>::update_installed_plugin(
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
                        let method = UpdateInstalledPluginSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.PluginService/SetInstalledPluginEnabled" => {
                    #[allow(non_camel_case_types)]
                    struct SetInstalledPluginEnabledSvc<T: PluginService>(pub Arc<T>);
                    impl<
                        T: PluginService,
                    > tonic::server::UnaryService<
                        super::SetInstalledPluginEnabledRequest,
                    > for SetInstalledPluginEnabledSvc<T> {
                        type Response = super::SetInstalledPluginEnabledResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<
                                super::SetInstalledPluginEnabledRequest,
                            >,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as PluginService>::set_installed_plugin_enabled(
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
                        let method = SetInstalledPluginEnabledSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.PluginService/UninstallPlugin" => {
                    #[allow(non_camel_case_types)]
                    struct UninstallPluginSvc<T: PluginService>(pub Arc<T>);
                    impl<
                        T: PluginService,
                    > tonic::server::UnaryService<super::UninstallPluginRequest>
                    for UninstallPluginSvc<T> {
                        type Response = super::UninstallPluginResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UninstallPluginRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as PluginService>::uninstall_plugin(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UninstallPluginSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for PluginServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.PluginService";
    impl<T> tonic::server::NamedService for PluginServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
/// Generated client implementations.
pub mod skill_service_client {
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
    pub struct SkillServiceClient<T> {
        inner: tonic::client::Grpc<T>,
    }
    impl SkillServiceClient<tonic::transport::Channel> {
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
    impl<T> SkillServiceClient<T>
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
        ) -> SkillServiceClient<InterceptedService<T, F>>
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
            SkillServiceClient::new(InterceptedService::new(inner, interceptor))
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
        pub async fn create_skill(
            &mut self,
            request: impl tonic::IntoRequest<super::CreateSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateSkillResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/CreateSkill",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new("lobehub.v1.integration.SkillService", "CreateSkill"),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_skill(
            &mut self,
            request: impl tonic::IntoRequest<super::GetSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetSkillResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/GetSkill",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new("lobehub.v1.integration.SkillService", "GetSkill"),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_skills(
            &mut self,
            request: impl tonic::IntoRequest<super::ListSkillsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListSkillsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/ListSkills",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new("lobehub.v1.integration.SkillService", "ListSkills"),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn update_skill(
            &mut self,
            request: impl tonic::IntoRequest<super::UpdateSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateSkillResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/UpdateSkill",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new("lobehub.v1.integration.SkillService", "UpdateSkill"),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn delete_skill(
            &mut self,
            request: impl tonic::IntoRequest<super::DeleteSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteSkillResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/DeleteSkill",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new("lobehub.v1.integration.SkillService", "DeleteSkill"),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn publish_skill_version(
            &mut self,
            request: impl tonic::IntoRequest<super::PublishSkillVersionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PublishSkillVersionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/PublishSkillVersion",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SkillService",
                        "PublishSkillVersion",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_skill_versions(
            &mut self,
            request: impl tonic::IntoRequest<super::ListSkillVersionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListSkillVersionsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/ListSkillVersions",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SkillService",
                        "ListSkillVersions",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn get_skill_version(
            &mut self,
            request: impl tonic::IntoRequest<super::GetSkillVersionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetSkillVersionResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/GetSkillVersion",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SkillService",
                        "GetSkillVersion",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn bind_agent_skill(
            &mut self,
            request: impl tonic::IntoRequest<super::BindAgentSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BindAgentSkillResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/BindAgentSkill",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SkillService",
                        "BindAgentSkill",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn unbind_agent_skill(
            &mut self,
            request: impl tonic::IntoRequest<super::UnbindAgentSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnbindAgentSkillResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/UnbindAgentSkill",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SkillService",
                        "UnbindAgentSkill",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
        pub async fn list_agent_skill_bindings(
            &mut self,
            request: impl tonic::IntoRequest<super::ListAgentSkillBindingsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAgentSkillBindingsResponse>,
            tonic::Status,
        > {
            self.inner
                .ready()
                .await
                .map_err(|e| {
                    tonic::Status::unknown(
                        format!("Service was not ready: {}", e.into()),
                    )
                })?;
            let codec = tonic_prost::ProstCodec::default();
            let path = http::uri::PathAndQuery::from_static(
                "/lobehub.v1.integration.SkillService/ListAgentSkillBindings",
            );
            let mut req = request.into_request();
            req.extensions_mut()
                .insert(
                    GrpcMethod::new(
                        "lobehub.v1.integration.SkillService",
                        "ListAgentSkillBindings",
                    ),
                );
            self.inner.unary(req, path, codec).await
        }
    }
}
/// Generated server implementations.
pub mod skill_service_server {
    #![allow(
        unused_variables,
        dead_code,
        missing_docs,
        clippy::wildcard_imports,
        clippy::let_unit_value,
    )]
    use tonic::codegen::*;
    /// Generated trait containing gRPC methods that should be implemented for use with SkillServiceServer.
    #[async_trait]
    pub trait SkillService: std::marker::Send + std::marker::Sync + 'static {
        async fn create_skill(
            &self,
            request: tonic::Request<super::CreateSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::CreateSkillResponse>,
            tonic::Status,
        >;
        async fn get_skill(
            &self,
            request: tonic::Request<super::GetSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetSkillResponse>,
            tonic::Status,
        >;
        async fn list_skills(
            &self,
            request: tonic::Request<super::ListSkillsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListSkillsResponse>,
            tonic::Status,
        >;
        async fn update_skill(
            &self,
            request: tonic::Request<super::UpdateSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UpdateSkillResponse>,
            tonic::Status,
        >;
        async fn delete_skill(
            &self,
            request: tonic::Request<super::DeleteSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::DeleteSkillResponse>,
            tonic::Status,
        >;
        async fn publish_skill_version(
            &self,
            request: tonic::Request<super::PublishSkillVersionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::PublishSkillVersionResponse>,
            tonic::Status,
        >;
        async fn list_skill_versions(
            &self,
            request: tonic::Request<super::ListSkillVersionsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListSkillVersionsResponse>,
            tonic::Status,
        >;
        async fn get_skill_version(
            &self,
            request: tonic::Request<super::GetSkillVersionRequest>,
        ) -> std::result::Result<
            tonic::Response<super::GetSkillVersionResponse>,
            tonic::Status,
        >;
        async fn bind_agent_skill(
            &self,
            request: tonic::Request<super::BindAgentSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::BindAgentSkillResponse>,
            tonic::Status,
        >;
        async fn unbind_agent_skill(
            &self,
            request: tonic::Request<super::UnbindAgentSkillRequest>,
        ) -> std::result::Result<
            tonic::Response<super::UnbindAgentSkillResponse>,
            tonic::Status,
        >;
        async fn list_agent_skill_bindings(
            &self,
            request: tonic::Request<super::ListAgentSkillBindingsRequest>,
        ) -> std::result::Result<
            tonic::Response<super::ListAgentSkillBindingsResponse>,
            tonic::Status,
        >;
    }
    #[derive(Debug)]
    pub struct SkillServiceServer<T> {
        inner: Arc<T>,
        accept_compression_encodings: EnabledCompressionEncodings,
        send_compression_encodings: EnabledCompressionEncodings,
        max_decoding_message_size: Option<usize>,
        max_encoding_message_size: Option<usize>,
    }
    impl<T> SkillServiceServer<T> {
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
    impl<T, B> tonic::codegen::Service<http::Request<B>> for SkillServiceServer<T>
    where
        T: SkillService,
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
                "/lobehub.v1.integration.SkillService/CreateSkill" => {
                    #[allow(non_camel_case_types)]
                    struct CreateSkillSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::CreateSkillRequest>
                    for CreateSkillSvc<T> {
                        type Response = super::CreateSkillResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::CreateSkillRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::create_skill(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = CreateSkillSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/GetSkill" => {
                    #[allow(non_camel_case_types)]
                    struct GetSkillSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::GetSkillRequest>
                    for GetSkillSvc<T> {
                        type Response = super::GetSkillResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetSkillRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::get_skill(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetSkillSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/ListSkills" => {
                    #[allow(non_camel_case_types)]
                    struct ListSkillsSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::ListSkillsRequest>
                    for ListSkillsSvc<T> {
                        type Response = super::ListSkillsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListSkillsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::list_skills(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListSkillsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/UpdateSkill" => {
                    #[allow(non_camel_case_types)]
                    struct UpdateSkillSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::UpdateSkillRequest>
                    for UpdateSkillSvc<T> {
                        type Response = super::UpdateSkillResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UpdateSkillRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::update_skill(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UpdateSkillSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/DeleteSkill" => {
                    #[allow(non_camel_case_types)]
                    struct DeleteSkillSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::DeleteSkillRequest>
                    for DeleteSkillSvc<T> {
                        type Response = super::DeleteSkillResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::DeleteSkillRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::delete_skill(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = DeleteSkillSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/PublishSkillVersion" => {
                    #[allow(non_camel_case_types)]
                    struct PublishSkillVersionSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::PublishSkillVersionRequest>
                    for PublishSkillVersionSvc<T> {
                        type Response = super::PublishSkillVersionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::PublishSkillVersionRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::publish_skill_version(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = PublishSkillVersionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/ListSkillVersions" => {
                    #[allow(non_camel_case_types)]
                    struct ListSkillVersionsSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::ListSkillVersionsRequest>
                    for ListSkillVersionsSvc<T> {
                        type Response = super::ListSkillVersionsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListSkillVersionsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::list_skill_versions(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = ListSkillVersionsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/GetSkillVersion" => {
                    #[allow(non_camel_case_types)]
                    struct GetSkillVersionSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::GetSkillVersionRequest>
                    for GetSkillVersionSvc<T> {
                        type Response = super::GetSkillVersionResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::GetSkillVersionRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::get_skill_version(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = GetSkillVersionSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/BindAgentSkill" => {
                    #[allow(non_camel_case_types)]
                    struct BindAgentSkillSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::BindAgentSkillRequest>
                    for BindAgentSkillSvc<T> {
                        type Response = super::BindAgentSkillResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::BindAgentSkillRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::bind_agent_skill(&inner, request).await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = BindAgentSkillSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/UnbindAgentSkill" => {
                    #[allow(non_camel_case_types)]
                    struct UnbindAgentSkillSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::UnbindAgentSkillRequest>
                    for UnbindAgentSkillSvc<T> {
                        type Response = super::UnbindAgentSkillResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::UnbindAgentSkillRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::unbind_agent_skill(&inner, request)
                                    .await
                            };
                            Box::pin(fut)
                        }
                    }
                    let accept_compression_encodings = self.accept_compression_encodings;
                    let send_compression_encodings = self.send_compression_encodings;
                    let max_decoding_message_size = self.max_decoding_message_size;
                    let max_encoding_message_size = self.max_encoding_message_size;
                    let inner = self.inner.clone();
                    let fut = async move {
                        let method = UnbindAgentSkillSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
                            .apply_max_message_size_config(
                                max_decoding_message_size,
                                max_encoding_message_size,
                            );
                        let res = grpc.unary(method, req).await;
                        Ok(res)
                    };
                    Box::pin(fut)
                }
                "/lobehub.v1.integration.SkillService/ListAgentSkillBindings" => {
                    #[allow(non_camel_case_types)]
                    struct ListAgentSkillBindingsSvc<T: SkillService>(pub Arc<T>);
                    impl<
                        T: SkillService,
                    > tonic::server::UnaryService<super::ListAgentSkillBindingsRequest>
                    for ListAgentSkillBindingsSvc<T> {
                        type Response = super::ListAgentSkillBindingsResponse;
                        type Future = BoxFuture<
                            tonic::Response<Self::Response>,
                            tonic::Status,
                        >;
                        fn call(
                            &mut self,
                            request: tonic::Request<super::ListAgentSkillBindingsRequest>,
                        ) -> Self::Future {
                            let inner = Arc::clone(&self.0);
                            let fut = async move {
                                <T as SkillService>::list_agent_skill_bindings(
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
                        let method = ListAgentSkillBindingsSvc(inner);
                        let codec = tonic_prost::ProstCodec::default();
                        let mut grpc = tonic::server::Grpc::new(codec)
                            .apply_compression_config(
                                accept_compression_encodings,
                                send_compression_encodings,
                            )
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
    impl<T> Clone for SkillServiceServer<T> {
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
    pub const SERVICE_NAME: &str = "lobehub.v1.integration.SkillService";
    impl<T> tonic::server::NamedService for SkillServiceServer<T> {
        const NAME: &'static str = SERVICE_NAME;
    }
}
