use crate::db::Store;
use crate::plugins::PluginManager;
use crate::sse::SseHub;

pub struct AppState {
    pub store: Store,
    pub sse: SseHub,
    pub http: reqwest::Client,
    pub plugins: PluginManager,
    #[cfg(feature = "webauthn")]
    pub wa: crate::webauthn::WaState,
    pub secure_cookie: bool,
    pub vapid_public: String,
    pub vapid_private: String,
    pub vapid_subject: String,
}