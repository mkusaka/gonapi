//! Matched Node-API calls for the public benchmark fixture.
use napi::bindgen_prelude::Buffer;
use napi_derive::napi;

#[napi(object)]
pub struct User {
    pub id: i32,
    pub age: i32,
    pub score: f64,
    pub active: bool,
    pub name: String,
}

#[napi]
pub fn noop() {}

#[napi]
pub fn add(a: f64, b: f64) -> f64 {
    a + b
}

#[napi]
pub fn echo(value: String) -> String {
    value
}

#[napi]
pub fn copy_bytes(input: Buffer) -> Buffer {
    // Snapshot the input. The Vec can become a separately owned JS Buffer.
    // With external buffers enabled this avoids a second copy.
    input.to_vec().into()
}

#[napi]
pub fn copy_view(input: Buffer) -> Buffer {
    // Borrow input storage. The output still owns a separate allocation.
    input.to_vec().into()
}

#[napi]
pub fn read(user: User) -> f64 {
    f64::from(user.id)
        + f64::from(user.age)
        + user.score
        + user.name.len() as f64
        + if user.active { 1.0 } else { 0.0 }
}

#[napi]
pub fn make_user(id: i32) -> User {
    User {
        id,
        age: 31,
        score: 9.5,
        active: true,
        name: "Alice".to_string(),
    }
}

#[napi]
pub async fn double_async(n: i32) -> i32 {
    n * 2
}

#[napi]
pub fn read_many(users: Vec<User>) -> f64 {
    users.into_iter().map(read).sum()
}

#[napi]
pub fn make_many(count: i32) -> Vec<User> {
    if !(0..=10000).contains(&count) {
        return Vec::new();
    }
    (0..count).map(make_user).collect()
}

#[napi]
pub fn xor_bytes(input: Buffer) -> Buffer {
    let mut owned = input.to_vec();
    for byte in &mut owned {
        *byte ^= 0x5a;
    }
    owned.into()
}

#[napi]
pub fn xor_in_place(mut input: Buffer) {
    for byte in input.as_mut() {
        *byte ^= 0x5a;
    }
}
