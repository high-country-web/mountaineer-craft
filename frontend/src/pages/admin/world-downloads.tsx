import AdminLayout from "@/components/admin-layout";
import AdminWorldBackupCard from "@/components/admin-world-backup";

export default function AdminWorldDownloadsPage() {
  return (
    <AdminLayout
      title="World downloads"
      description="Manage world backups and the latest published download."
    >
      <AdminWorldBackupCard />
    </AdminLayout>
  );
}

export { getAdminPageProps as getServerSideProps } from "@/lib/admin-page";
