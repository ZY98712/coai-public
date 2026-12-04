import { useEffect, useState } from "react";

// Whether the privacy consent dialog is open or not yet decided (19.58):
// other one-time notices (memory) wait until it is done, so two dialogs are
// never shown on top of each other.

let pending = true;
const event = "privacy-pending-changed";

export function setPrivacyPending(value: boolean) {
  if (pending === value) return;
  pending = value;
  window.dispatchEvent(new Event(event));
}

export function usePrivacyPending(): boolean {
  const [value, setValue] = useState(pending);
  useEffect(() => {
    const update = () => setValue(pending);
    update();
    window.addEventListener(event, update);
    return () => window.removeEventListener(event, update);
  }, []);
  return value;
}
