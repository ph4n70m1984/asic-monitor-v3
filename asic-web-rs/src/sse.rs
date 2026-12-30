use crate::auth::VerifiedAuth;
use crate::state::AppState;
use axum::{
    extract::State,
    http::{header, HeaderMap, HeaderValue},
    response::{
        sse::{Event, KeepAlive, Sse},
        IntoResponse,
    },
};
use futures_util::stream::{self, StreamExt};
use serde::Serialize;
use std::{
    collections::HashMap,
    convert::Infallible,
    sync::{Arc, RwLock},
    time::Duration,
};
use tokio::sync::broadcast;
use tokio_stream::wrappers::BroadcastStream;

#[derive(Clone, Debug)]
pub struct SseMessage {
    pub event: String,
    pub data: String,
}

#[derive(Default)]
pub struct SseHub {
    channels: RwLock<HashMap<i64, broadcast::Sender<SseMessage>>>,
}

impl SseHub {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn subscribe(&self, user_id: i64) -> broadcast::Receiver<SseMessage> {
        if let Some(tx) = self.channels.read().unwrap().get(&user_id) {
            return tx.subscribe();
        }
        let mut map = self.channels.write().unwrap();
        let tx = map
            .entry(user_id)
            .or_insert_with(|| broadcast::channel(64).0);
        tx.subscribe()
    }

    pub fn publish<T: Serialize>(&self, user_id: i64, event: &str, data: &T) {
        let Ok(json) = serde_json::to_string(data) else {
            return;
        };
        if let Some(tx) = self.channels.read().unwrap().get(&user_id) {
            let _ = tx.send(SseMessage {
                event: event.to_string(),
                data: json,
            });
        }
    }

    #[allow(dead_code)]
    pub fn publish_all<T: Serialize>(&self, event: &str, data: &T) {
        let Ok(json) = serde_json::to_string(data) else {
            return;
        };
        let msg = SseMessage {
            event: event.to_string(),
            data: json,
        };
        for tx in self.channels.read().unwrap().values() {
            let _ = tx.send(msg.clone());
        }
    }
}

pub async fn handle_sse_stream(
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> impl IntoResponse {
    let rx = state.sse.subscribe(auth.user_id);

    let initial = stream::once(async {
        Ok::<Event, Infallible>(Event::default().event("connected").data(r#"{"ok":true}"#))
    });

    let updates = BroadcastStream::new(rx).filter_map(|res| async move {
        match res {
            Ok(msg) => Some(Ok::<Event, Infallible>(
                Event::default().event(msg.event).data(msg.data),
            )),
            Err(_) => None,
        }
    });

    let sse = Sse::new(initial.chain(updates)).keep_alive(
        KeepAlive::new()
            .interval(Duration::from_secs(15))
            .text("ping"),
    );

    let mut headers = HeaderMap::new();
    headers.insert(
        header::HeaderName::from_static("x-accel-buffering"),
        HeaderValue::from_static("no"),
    );

    (headers, sse)
}