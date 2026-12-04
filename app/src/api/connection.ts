import { tokenField, websocketEndpoint } from "@/conf/bootstrap.ts";
import { getMemory } from "@/utils/memory.ts";
import { getErrorMessage } from "@/utils/base.ts";
import { Mask } from "@/masks/types.ts";
import { toast } from "sonner";

export const endpoint = `${websocketEndpoint}/chat`;
export const maxRetry = 60; // 30s max websocket retry
export const maxConnection = 5;

export type StreamMessage = {
  conversation?: number;
  keyword?: string;
  quota?: number;
  frozen?: number;
  message: string;
  end: boolean;
  // the connection dropped while the answer was being written
  dropped?: boolean;
  // a Claude request failed on the provider's side: offer GPT / Gemini (19.65)
  retry?: boolean;
  // a video failed after the provider started it: ask before making it again (19.66)
  regenerate?: boolean;
  plan?: boolean;
  title?: string;
  search_query?: {
    type: string;
    search_queries: string[];
  };
  search_result?: {
    type: string;
    search_results: Array<{
      url: string;
      title: string;
      snippet: string;
      published_at?: number;
      site_name?: string;
      site_icon?: string;
    }>;
  };
  search_index?: {
    type: string;
    search_indexes: Array<{
      url: string;
      cite_index: number;
    }>;
  };
  tool_call?: {
    name: string;
    arguments?: unknown;
    result?: string;
    error?: string;
    status: "start" | "executing" | "success" | "error";
  };
  response_type?: string;
};

export type ChatProps = {
  type?: string;
  message: string;
  model: string;
  web?: boolean;
  web_search_mode?: "quick" | "detailed";
  web_page_summary?: boolean;
  think?: boolean;
  context?: number;
  ignore_context?: boolean;

  // mcp related fields
  enable_mcp?: boolean;
  mcp_plugin_id?: number;

  max_tokens?: number;
  temperature?: number;
  top_p?: number;
  top_k?: number;
  presence_penalty?: number;
  frequency_penalty?: number;
  repetition_penalty?: number;

  // saving settings
  slim?: boolean;
  reasoning_effort?: string;

  // "原文件发给 AI": PDFs as data URLs (GPT / Claude)
  files?: { name: string; data: string }[];
  // "使用知识库": related passages of the user's documents
  knowledge?: boolean;
  // "自动选模型": the model for each kind of message
  auto_models?: Record<string, string>;

  // video models (xAI Grok Imagine)
  video_seconds?: number;
  video_resolution?: string;
  video_aspect_ratio?: string;
};

type StreamCallback = (id: number, message: StreamMessage) => void;

export class Connection {
  protected connection?: WebSocket;
  protected callback?: StreamCallback;
  protected stack?: Record<string, any>;
  public id: number;
  public state: boolean;
  // closed on purpose (conversation deleted, replaced, too many open):
  // do not reconnect. It used to reconnect every 3 seconds forever.
  protected closed: boolean;
  // an answer is being written: if the connection drops meanwhile, the
  // message is marked ended (it used to spin forever)
  protected streaming: boolean;
  // counts the answers started: a timer set for one answer can tell it
  // apart from an answer started later
  protected streamCount: number;
  protected retryDelay: number;
  // incognito (19.105): the server does not save this conversation
  public incognito: boolean;

  public constructor(id: number, callback?: StreamCallback, incognito = false) {
    this.incognito = incognito;
    this.state = false;
    this.closed = false;
    this.streaming = false;
    this.streamCount = 0;
    this.retryDelay = 1000;
    this.id = id;

    callback && this.setCallback(callback);
  }

  public init(): void {
    const socket = new WebSocket(endpoint);
    this.connection = socket;
    this.state = false;
    socket.onopen = () => {
      if (this.connection !== socket) return;
      this.state = true;
      this.retryDelay = 1000;
      this.send({
        token: getMemory(tokenField) || "anonymous",
        id: this.id,
        ...(this.incognito ? { incognito: true } : {}),
      });
    };
    socket.onclose = (event) => {
      if (this.connection !== socket) return; // an old socket
      this.state = false;

      this.stack = {
        error: "websocket connection failed",
        code: event.code,
        reason: event.reason,
        endpoint: endpoint,
      };

      if (this.streaming) {
        // the answer was cut: end it, so the page does not wait forever
        this.streaming = false;
        this.triggerCallback({ message: "", end: true, dropped: true });
      }
      if (this.closed) return;

      // reconnect with a growing delay (1 s up to 30 s)
      const delay = this.retryDelay;
      this.retryDelay = Math.min(this.retryDelay * 2, 30000);
      setTimeout(() => {
        if (this.closed || this.connection !== socket) return;
        console.debug(`[connection] reconnecting... (id: ${this.id})`);
        this.init();
      }, delay);
    };
    socket.onmessage = (event) => {
      if (this.connection !== socket) return;
      const message = JSON.parse(event.data) as StreamMessage;
      if (message.end) this.streaming = false;
      this.triggerCallback(message);
    };
  }

  public send(data: Record<string, unknown>): boolean {
    if (this.closed) return false;
    if (!this.state || !this.connection) {
      if (this.connection === undefined) this.init();
      console.debug("[connection] connection not ready, retrying in 500ms...");
      return false;
    }
    this.connection.send(JSON.stringify(data));
    return true;
  }

  public sendWithRetry(t: any, data: ChatProps, times?: number): void {
    // a message or "write again" starts an answer
    const answer =
      data.type === undefined ||
      data.type === "chat" ||
      data.type === "restart";
    try {
      if (!times || times < maxRetry) {
        if (this.send(data)) {
          if (answer) {
            this.streaming = true;
            this.streamCount++;
          }
        } else {
          setTimeout(() => {
            this.sendWithRetry(t, data, (times ?? 0) + 1);
          }, 500);
        }

        return;
      }
    } catch (e) {
      console.warn(
        `[connection] failed to send message: ${getErrorMessage(e)}`,
      );
    }

    // only a message or "write again" has an answer waiting for the error;
    // an edit, removal or stop that could not be sent just gives up (it
    // used to add the error to the last answer)
    if (!answer) {
      this.stack = undefined;
      t && toast.error(t("request-failed"));
      return;
    }

    const trace = JSON.stringify(
      this.stack ?? {
        message: data.message,
        endpoint: endpoint,
      },
      null,
      2,
    );
    this.stack = undefined;

    t &&
      this.triggerCallback({
        message: `${t("request-failed")}\n\`\`\`json\n${trace}\n\`\`\`\n`,
        end: true,
      });
  }

  public sendEvent(t: any, event: string, data?: string, props?: ChatProps) {
    this.sendWithRetry(t, {
      type: event,
      message: data || "",
      model: "event",
      ...props,
    });
  }

  public sendStopEvent(t: any) {
    this.sendEvent(t, "stop");
  }

  public sendRestartEvent(t: any, data?: ChatProps) {
    this.sendEvent(t, "restart", undefined, data);
  }

  public sendMaskEvent(t: any, mask: Mask) {
    this.sendEvent(t, "mask", JSON.stringify(mask.context));
  }

  public sendEditEvent(t: any, id: number, message: string) {
    this.sendEvent(t, "edit", `${id}:${message}`);
  }

  public sendRemoveEvent(t: any, id: number) {
    this.sendEvent(t, "remove", id.toString());
  }

  public close(): void {
    this.closed = true;
    if (!this.connection) return;
    this.connection.close();
  }

  public isStreaming(): boolean {
    return this.streaming;
  }

  public getStreamCount(): number {
    return this.streamCount;
  }

  public setCallback(callback?: StreamCallback): void {
    this.callback = callback;
  }

  protected triggerCallback(message: StreamMessage): void {
    this.callback && this.callback(this.id, message);
  }

  public setId(id: number): void {
    this.id = id;
  }
}

export class ConnectionStack {
  protected connections: Connection[];
  protected callback?: StreamCallback;

  public constructor(callback?: StreamCallback) {
    this.connections = [];
    this.callback = callback;
  }

  public getConnection(id: number): Connection | undefined {
    return this.connections.find((conn) => conn.id === id);
  }

  public createConnection(id: number, incognito = false): Connection {
    const conn = new Connection(id, this.triggerCallback.bind(this), incognito);
    this.connections.push(conn);

    // max connection garbage collection: the oldest one not writing an
    // answer (closing one that is would cut its answer off)
    if (this.connections.length > maxConnection) {
      const index = this.connections.findIndex(
        (other) => other !== conn && !other.isStreaming(),
      );
      if (index !== -1) this.connections.splice(index, 1)[0].close();
    }
    return conn;
  }

  public send(id: number, t: any, props: ChatProps) {
    const conn = this.getConnection(id);
    if (!conn) return false;

    conn.sendWithRetry(t, props);
    return true;
  }

  public hasConnection(id: number): boolean {
    return this.connections.some((conn) => conn.id === id);
  }

  public setCallback(callback?: StreamCallback): void {
    this.callback = callback;
  }

  public sendStopEvent(id: number, t: any) {
    const conn = this.getConnection(id);
    conn && conn.sendStopEvent(t);
  }

  public sendRestartEvent(id: number, t: any, data?: ChatProps) {
    const conn = this.getConnection(id);
    conn && conn.sendRestartEvent(t, data);
  }

  public sendEditEvent(id: number, t: any, messageId: number, message: string) {
    const conn = this.getConnection(id);
    conn && conn.sendEditEvent(t, messageId, message);
  }

  public sendRemoveEvent(id: number, t: any, messageId: number) {
    const conn = this.getConnection(id);
    conn && conn.sendRemoveEvent(t, messageId);
  }

  // remove closes the connection of a deleted conversation and forgets it
  public remove(id: number): void {
    this.connections = this.connections.filter((conn) => {
      if (conn.id !== id) return true;
      conn.close();
      return false;
    });
  }

  public removeAll(): void {
    this.connections.forEach((conn) => conn.close());
    this.connections = [];
  }

  public raiseConnection(id: number): void {
    const conn = this.getConnection(-1);
    if (!conn) return;

    // a connection already open for that id would get its messages too
    this.connections = this.connections.filter((other) => {
      if (other === conn || other.id !== id) return true;
      other.close();
      return false;
    });
    conn.setId(id);
  }

  public triggerCallback(id: number, message: StreamMessage): void {
    this.callback && this.callback(id, message);
  }
}
