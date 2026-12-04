import "@/assets/pages/chat.less";
import { useSelector } from "react-redux";
import ChatWrapper from "@/components/home/ChatWrapper.tsx";
import Welcome from "@/components/home/Welcome.tsx";
import { selectAuthenticated, selectInit } from "@/store/auth.ts";
import { getMemory } from "@/utils/memory.ts";
import { tokenField } from "@/conf/bootstrap.ts";

function Home() {
  const init = useSelector(selectInit);
  const auth = useSelector(selectAuthenticated);
  // Visitors who are not signed in get the getting-started page instead of
  // a chat box (models need an account and a balance). Without a stored
  // token we know that at once; with one, wait for it to be checked.
  const signedOut = !auth && (init || getMemory(tokenField) === "");

  if (signedOut) {
    return (
      <div className={`home-page flex flex-row flex-1`}>
        <Welcome />
      </div>
    );
  }

  return (
    <div className={`home-page flex flex-row flex-1`}>
      <ChatWrapper />
    </div>
  );
}

export default Home;
