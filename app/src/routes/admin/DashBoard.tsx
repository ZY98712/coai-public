import InfoBox from "@/components/admin/InfoBox.tsx";
import ChartBox from "@/components/admin/ChartBox.tsx";
import PaymentHealth from "@/components/admin/PaymentHealth.tsx";
import VoiceHealth from "@/components/admin/VoiceHealth.tsx";

function DashBoard() {
  return (
    <div className="bg-background w-full h-full">
      <div className={`dashboard bg-muted/10`}>
        <PaymentHealth link />
        <VoiceHealth />
        <InfoBox />
        <ChartBox />
      </div>
    </div>
  );
}

export default DashBoard;
