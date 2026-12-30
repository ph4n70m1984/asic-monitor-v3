use aes_gcm::{
    aead::{Aead, KeyInit},
    Aes256Gcm, Nonce,
};
use anyhow::{anyhow, Result};
use argon2::{Algorithm, Argon2, Params, Version};
use base64::{
    engine::general_purpose::{STANDARD as B64_STD, STANDARD_NO_PAD as B64_RAW_STD, URL_SAFE_NO_PAD as B64_RAW_URL},
    Engine as _,
};
use rand::RngCore;
use sha2::{Digest, Sha256};
use subtle::ConstantTimeEq;

pub fn hash_password(password: &str) -> Result<String> {
    let mut salt = [0u8; 16];
    rand::thread_rng().fill_bytes(&mut salt);

    let params = Params::new(64 * 1024, 3, 4, Some(32))
        .map_err(|e| anyhow!("argon2 params: {e}"))?;
    let argon2 = Argon2::new(Algorithm::Argon2id, Version::V0x13, params);

    let mut hash = [0u8; 32];
    argon2
        .hash_password_into(password.as_bytes(), &salt, &mut hash)
        .map_err(|e| anyhow!("argon2 hash: {e}"))?;

    Ok(format!(
        "argon2id${}${}",
        B64_RAW_STD.encode(salt),
        B64_RAW_STD.encode(hash)
    ))
}

pub fn verify_password(password: &str, encoded: &str) -> bool {
    let parts: Vec<&str> = encoded.split('$').collect();
    if parts.len() != 3 || parts[0] != "argon2id" {
        return false;
    }
    let Ok(salt) = B64_RAW_STD.decode(parts[1]) else {
        return false;
    };
    let Ok(expected) = B64_RAW_STD.decode(parts[2]) else {
        return false;
    };
    let Ok(params) = Params::new(64 * 1024, 3, 4, Some(expected.len())) else {
        return false;
    };
    let argon2 = Argon2::new(Algorithm::Argon2id, Version::V0x13, params);

    let mut actual = vec![0u8; expected.len()];
    if argon2
        .hash_password_into(password.as_bytes(), &salt, &mut actual)
        .is_err()
    {
        return false;
    }
    actual.ct_eq(&expected).into()
}

pub fn new_session_token() -> String {
    let mut b = [0u8; 32];
    rand::thread_rng().fill_bytes(&mut b);
    B64_RAW_URL.encode(b)
}

pub fn hash_token(s: &str) -> String {
    let sum = Sha256::digest(s.as_bytes());
    hex::encode(sum)
}

#[derive(Clone)]
pub struct CryptoBox {
    key: [u8; 32],
}

impl CryptoBox {
    pub fn from_base64(master_key_b64: &str) -> Result<Self> {
        let raw = B64_STD
            .decode(master_key_b64.trim())
            .map_err(|_| anyhow!("CONFIG_MASTER_KEY: некорректный base64"))?;
        let key: [u8; 32] = raw
            .try_into()
            .map_err(|_| anyhow!("CONFIG_MASTER_KEY должен быть ровно 32 байта"))?;
        Ok(Self { key })
    }

    pub fn encrypt(&self, plaintext: &str) -> Result<String> {
        if plaintext.is_empty() {
            return Ok(String::new());
        }
        let cipher = Aes256Gcm::new_from_slice(&self.key)
            .map_err(|e| anyhow!("aes init: {e}"))?;
        let mut nonce_bytes = [0u8; 12];
        rand::thread_rng().fill_bytes(&mut nonce_bytes);
        let nonce = Nonce::from_slice(&nonce_bytes);

        let ct = cipher
            .encrypt(nonce, plaintext.as_bytes())
            .map_err(|e| anyhow!("aes encrypt: {e}"))?;

        let mut out = Vec::with_capacity(12 + ct.len());
        out.extend_from_slice(&nonce_bytes);
        out.extend_from_slice(&ct);
        Ok(B64_STD.encode(out))
    }

    pub fn decrypt(&self, encoded: &str) -> Result<String> {
        if encoded.is_empty() {
            return Ok(String::new());
        }
        let raw = B64_STD.decode(encoded)?;
        if raw.len() < 12 {
            return Err(anyhow!("ciphertext too short"));
        }
        let (nonce_bytes, ct) = raw.split_at(12);
        let cipher = Aes256Gcm::new_from_slice(&self.key)
            .map_err(|e| anyhow!("aes init: {e}"))?;
        let plain = cipher
            .decrypt(Nonce::from_slice(nonce_bytes), ct)
            .map_err(|e| anyhow!("aes decrypt: {e}"))?;
        Ok(String::from_utf8(plain)?)
    }
}