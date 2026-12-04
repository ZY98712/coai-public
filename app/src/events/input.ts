import { EventCommitter } from "@/events/struct.ts";

// inputEvent puts text into the chat input box ("use this message"): the
// box is controlled by ChatWrapper, which listens to it (setting the
// textarea's value directly left React's state empty)
export const inputEvent = new EventCommitter<string>({
  name: "input",
});
