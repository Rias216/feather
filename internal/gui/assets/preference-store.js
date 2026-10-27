// localStorage provides immediate startup preferences. A committed IndexedDB
// backup also survives a WebView2 browser process being terminated before its
// localStorage write-behind cache reaches disk.
let preferenceDatabase;
function database() {
  return preferenceDatabase ||= new Promise((resolve, reject) => {
    if (typeof indexedDB === "undefined") return reject(Error("Preference backup unavailable"));
    const request = indexedDB.open("feather.preferences", 1);
    request.onupgradeneeded = () => request.result.createObjectStore("preferences");
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
    request.onblocked = () => reject(Error("Preference backup is busy"));
  });
}
export function loadPreference(key) {
  return database().then(db => new Promise((resolve, reject) => {
    const tx = db.transaction("preferences", "readonly"), request = tx.objectStore("preferences").get(key);
    tx.oncomplete = () => resolve(request.result); tx.onerror = () => reject(tx.error); tx.onabort = () => reject(tx.error);
  }));
}
export function savePreference(key, value) {
  const snapshot = JSON.parse(JSON.stringify(value));
  return database().then(db => new Promise((resolve, reject) => {
    const tx = db.transaction("preferences", "readwrite"); tx.objectStore("preferences").put(snapshot, key);
    tx.oncomplete = () => resolve(); tx.onerror = () => reject(tx.error); tx.onabort = () => reject(tx.error);
  }));
}
