import AdminLayout from "@/components/admin-layout";
import AdminUsersCard from "@/components/admin-users";

export default function AdminUsersPage() {
  return (
    <AdminLayout title="Users" description="Browse people who have signed in to the website.">
      <AdminUsersCard />
    </AdminLayout>
  );
}

export { getAdminPageProps as getServerSideProps } from "@/lib/admin-page";
