//! Generated protocol bindings shared by all Rust native-backend crates.
//!
//! The source files under `gen/rust/` are produced by `buf generate`; never
//! edit them by hand.

#![allow(clippy::all)]
#![allow(warnings)]

pub mod common {
    pub mod v1 {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/common/v1/lobehub.common.v1.rs"
        ));
    }
}

pub mod v1 {
    pub mod agent {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/v1/agent/lobehub.v1.agent.rs"
        ));
    }
    pub mod conversation {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/v1/conversation/lobehub.v1.conversation.rs"
        ));
    }
    pub mod identity {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/v1/identity/lobehub.v1.identity.rs"
        ));
    }
    pub mod integration {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/v1/integration/lobehub.v1.integration.rs"
        ));
    }
    pub mod knowledge {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/v1/knowledge/lobehub.v1.knowledge.rs"
        ));
    }
    pub mod model {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/v1/model/lobehub.v1.model.rs"
        ));
    }
    pub mod workspace {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/v1/workspace/lobehub.v1.workspace.rs"
        ));
    }
}

pub mod internal {
    pub mod v1 {
        include!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../gen/rust/lobehub/internal/v1/lobehub.internal.v1.rs"
        ));
    }
}

/// Compile-time smoke check used by the skeleton worker binary.
pub fn skeleton_marker() {
    let _ = core::mem::size_of::<common::v1::Empty>();
    let _ = core::mem::size_of::<
        v1::identity::identity_service_client::IdentityServiceClient<tonic::transport::Channel>,
    >();
}
