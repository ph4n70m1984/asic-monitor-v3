use crate::auth::VerifiedAuth;
use crate::relay::{
    get_site_relay_creds, poll_relay_command_status, send_relay_command, RelayCommandReq,
};
use crate::state::AppState;
use axum::{
    extract::{
        ws::{Message, WebSocket, WebSocketUpgrade},
        State,
    },
    response::IntoResponse,
};
use futures_util::{SinkExt, StreamExt};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::sync::Arc;
use std::time::Duration;
use tokio::sync::mpsc;

#[derive(Debug, Deserialize)]
pub struct WsCommand {
    #[serde(default)]
    pub id: String,
    #[serde(default)]
    pub site_tag: String,
    #[serde(default)]
    pub ip: String,
    #[serde(default)]
    pub action: String, // pause | resume | restart | set_pools | relay_action
    pub payload: Option<Value>,
}

#[derive(Debug, Serialize)]
pub struct WsResponse {
    pub id: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub command_id: Option<String>,
    pub status: String, // queued | sent | ok | error
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
}

pub async fn handle_ws_control(
    ws: WebSocketUpgrade,
    State(state): State<Arc<AppState>>,
    VerifiedAuth(auth): VerifiedAuth,
) -> impl IntoResponse {
    ws.on_upgrade(move |socket| ws_loop(socket, state, auth.user_id))
}

async fn ws_loop(socket: WebSocket, state: Arc<AppState>, user_id: i64) {
    tracing::info!(user_id, "ws connected");
    let (mut ws_tx, mut ws_rx) = socket.split();
    let (tx, mut rx) = mpsc::unbounded_channel::<WsResponse>();

    let writer = tokio::spawn(async move {
        let mut ping_interval = tokio::time::interval(Duration::from_secs(25));
        // Пропускаем первый мгновенный тик
        ping_interval.tick().await;

        loop {
            tokio::select! {
                maybe_resp = rx.recv() => {
                    match maybe_resp {
                        Some(resp) => {
                            if let Ok(text) = serde_json::to_string(&resp) {
                                if ws_tx.send(Message::Text(text.into())).await.is_err() {
                                    break;
                                }
                            }
                        }
                        None => break,
                    }
                }
                _ = ping_interval.tick() => {
                    if ws_tx.send(Message::Ping(Vec::new().into())).await.is_err() {
                        break;
                    }
                }
            }
        }
    });

    while let Some(item) = ws_rx.next().await {
        let msg = match item {
            Ok(m) => m,
            Err(e) => {
                tracing::warn!(user_id, error = %e, "ws recv error");
                break;
            }
        };

        let text = match msg {
            Message::Text(t) => t.to_string(),
            Message::Binary(b) => String::from_utf8_lossy(&b).to_string(),
            Message::Ping(payload) => {
                let _ = payload;
                continue;
            }
            Message::Pong(_) => continue,
            Message::Close(frame) => {
                tracing::info!(user_id, ?frame, "ws closed by client");
                break;
            }
        };

        let cmd: WsCommand = match serde_json::from_str(&text) {
            Ok(c) => c,
            Err(_) => {
                let _ = tx.send(WsResponse {
                    id: String::new(),
                    command_id: None,
                    status: "error".into(),
                    error: Some("invalid json".into()),
                });
                continue;
            }
        };

        if cmd.id.is_empty() || cmd.site_tag.is_empty() || cmd.action.is_empty() {
            let _ = tx.send(WsResponse {
                id: cmd.id,
                command_id: None,
                status: "error".into(),
                error: Some("missing id, site_tag or action".into()),
            });
            continue;
        }

        match enqueue_site_command(&state, &cmd).await {
            Ok((relay_cmd_id, server_url, api_key)) => {
                let _ = tx.send(WsResponse {
                    id: cmd.id.clone(),
                    command_id: Some(relay_cmd_id.clone()),
                    status: "queued".into(),
                    error: None,
                });

                let tx_clone = tx.clone();
                let http = state.http.clone();
                let cmd_id = cmd.id.clone();
                let site_tag = cmd.site_tag.clone();
                let r_id = relay_cmd_id.clone();

                tokio::spawn(async move {
                    poll_relay_command_status(
                        http,
                        server_url,
                        site_tag,
                        api_key,
                        r_id.clone(),
                        move |st| {
                            let _ = tx_clone.send(WsResponse {
                                id: cmd_id.clone(),
                                command_id: Some(r_id.clone()),
                                status: st.status,
                                error: if st.error.is_empty() {
                                    None
                                } else {
                                    Some(st.error)
                                },
                            });
                        },
                    )
                    .await;
                });
            }
            Err(err) => {
                let _ = tx.send(WsResponse {
                    id: cmd.id,
                    command_id: None,
                    status: "error".into(),
                    error: Some(err.to_string()),
                });
            }
        }
    }

    writer.abort();
    tracing::info!(user_id, "ws disconnected");
}

async fn enqueue_site_command(
    state: &AppState,
    cmd: &WsCommand,
) -> anyhow::Result<(String, String, String)> {
    let (server_url, api_key) = get_site_relay_creds(state, &cmd.site_tag).await?;

    let mut req = RelayCommandReq {
        ip: cmd.ip.clone(),
        action: cmd.action.clone(),
        pools: None,
        restart: None,
        relay: None,
    };

    if let Some(payload) = &cmd.payload {
        if !payload.is_null() {
            match cmd.action.as_str() {
                "set_pools" => {
                    if let Some(pools) = payload.get("pools") {
                        req.pools = Some(pools.clone());
                        req.restart = payload.get("restart").and_then(|v| v.as_bool());
                    } else {
                        req.pools = Some(payload.clone());
                    }
                }
                "relay_action" => {
                    req.relay = Some(payload.clone());
                }
                _ => {}
            }
        }
    }

    let resp = send_relay_command(&state.http, &server_url, &cmd.site_tag, &api_key, &req).await?;
    if !resp.ok || resp.command_id.is_empty() {
        let msg = if resp.error.is_empty() {
            "relay rejected command".to_string()
        } else {
            resp.error
        };
        return Err(anyhow::anyhow!(msg));
    }

    Ok((resp.command_id, server_url, api_key))
}