import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;

public class Own {
    public static void main(String[] args) throws Exception {
        boolean failed = false;
        String[][] pairs = {{"127.0.0.1", "127.0.0.1"}, {null, "localhost"}, {null, "127.0.0.1"}, {"::1", "::1"}};
        for (String[] pair : pairs) {
            String name = "server on " + (pair[0] == null ? "all addresses" : pair[0]) + ", client to " + pair[1] + ": ";
            InetAddress address = pair[0] == null ? null : InetAddress.getByName(pair[0]);
            try (ServerSocket server = new ServerSocket(0, 5, address)) {
                server.setSoTimeout(3000);
                try (Socket client = new Socket(InetAddress.getByName(pair[1]), server.getLocalPort()); Socket accepted = server.accept()) {
                    System.out.println(name + "yes");
                }
            } catch (Exception e) {
                failed = true;
                System.out.println(name + "no, " + e);
            }
        }
        System.exit(failed ? 1 : 0);
    }
}
