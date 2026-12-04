import { createAsyncThunk, createSlice } from "@reduxjs/toolkit";
import { RootState } from "./index.ts";
import { getQuotaInfo, QuotaInfo } from "@/api/quota.ts";

export const quotaSlice = createSlice({
  name: "quota",
  initialState: {
    quota: 0,
    frozen: 0,
    // loaded turns true once the balance has been fetched, so a balance of
    // 0 can be told apart from "not known yet".
    loaded: false,
  },
  reducers: {
    setQuota: (state, action) => {
      state.quota = action.payload as number;
    },
  },
  extraReducers: (builder) => {
    builder.addCase(refreshQuota.fulfilled, (state, action) => {
      console.log(
        "[redux] receive task `refreshQuota` event: ",
        action.payload,
      );
      const info = action.payload as QuotaInfo;
      // a failed or throttled check keeps the last balance (19.71: it
      // showed "NaN" until the next refresh)
      if (!Number.isFinite(info.quota)) return;
      state.quota = info.quota;
      state.frozen = info.frozen;
      state.loaded = true;
    });
  },
});

export const { setQuota } = quotaSlice.actions;
export default quotaSlice.reducer;

export const quotaSelector = (state: RootState): number => state.quota.quota;
export const frozenSelector = (state: RootState): number => state.quota.frozen;
export const quotaLoadedSelector = (state: RootState): boolean =>
  state.quota.loaded;

export const refreshQuota = createAsyncThunk("quota/refreshQuota", async () => {
  return await getQuotaInfo();
});
