import { createSlice } from "@reduxjs/toolkit";
import { getKey, regenerateKey } from "@/api/addition.ts";
import { AppDispatch, RootState } from "./index.ts";

export const apiSlice = createSlice({
  name: "api",
  initialState: {
    key: "",
    ready: true, // false: the account has not topped up yet (risk control)
  },
  reducers: {
    setKey: (state, action) => {
      state.key = action.payload as string;
    },
    setReady: (state, action) => {
      state.ready = action.payload as boolean;
    },
  },
});

export const { setKey, setReady } = apiSlice.actions;
export default apiSlice.reducer;

export const keySelector = (state: RootState): string => state.api.key;
export const apiReadySelector = (state: RootState): boolean => state.api.ready;

export const getApiKey = async (dispatch: AppDispatch, retries?: boolean) => {
  const response = await getKey();
  if (response.status) {
    if (response.key.length === 0 && retries !== false) {
      await getApiKey(dispatch, false);
      return;
    }
    dispatch(setKey(response.key));
    dispatch(setReady(response.api_ready !== false));
  }
};

export const regenerateApiKey = async (dispatch: AppDispatch) => {
  const response = await regenerateKey();
  if (response.status) {
    dispatch(setKey(response.key));
  }

  return response;
};
