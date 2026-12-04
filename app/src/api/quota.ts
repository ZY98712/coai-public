import axios from "axios";

export async function getQuota(): Promise<number> {
  try {
    const response = await axios.get("/quota");
    if (response.data.status) {
      return response.data.quota as number;
    }
  } catch (e) {
    console.debug(e);
  }

  return NaN;
}

export type QuotaInfo = {
  quota: number;
  // held by requests that are still running; returned after they end
  frozen: number;
};

export async function getQuotaInfo(): Promise<QuotaInfo> {
  try {
    const response = await axios.get("/quota");
    if (response.data.status) {
      return {
        quota: response.data.quota as number,
        frozen: (response.data.frozen as number) || 0,
      };
    }
  } catch (e) {
    console.debug(e);
  }
  return { quota: NaN, frozen: 0 };
}
